// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
package com.syvoray.sfm;

import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.io.OutputStreamWriter;
import java.io.Writer;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.Collections;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.Properties;
import java.util.UUID;
import java.util.concurrent.TimeUnit;

/**
 * The share inbox on disk. Each batch of items shared to the app is a folder: the copied files,
 * each in a folder named after its position ({@code <batch>/<index>/<name>}), and, once committed,
 * a manifest written through a temporary file and a rename. A drain renames the manifest to the
 * delivered one; the files stay until the app has uploaded them, or until the sweep. So a share
 * waits on disk, not in memory, until the app drains it after sign-in, and a process death in
 * between loses nothing.
 *
 * <p>Plain Java without Android classes: tool/test-share-store.sh runs its tests on any JDK.
 */
public final class ShareStore {
    /** How long a batch folder stays after its last change, delivered or not. */
    public static final long RETENTION_MS = TimeUnit.DAYS.toMillis(7);

    /** The longest file name of the usual file systems, in UTF-8 bytes. */
    static final int MAX_NAME_BYTES = 255;

    static final String MANIFEST = "manifest.properties";
    static final String DELIVERED = "delivered.properties";

    /** More items than any share sheet sends: a bound for a damaged count. */
    private static final int MAX_ITEMS = 10_000;

    private final File root;

    public ShareStore(File root) {
        this.root = root;
    }

    /** A new, empty batch; nothing of it is visible to {@link #drain} before its commit. */
    public Batch newBatch() throws IOException {
        String id = UUID.randomUUID().toString();
        File directory = new File(root, id);
        if (!directory.mkdirs()) {
            throw new IOException("cannot create a batch folder");
        }
        return new Batch(id, directory);
    }

    /**
     * The committed, undelivered batches, oldest first, in the channel format of sfm_platform:
     * {@code {id, items}}, each item {@code {kind: file, path, name, mime, size, modified_ms}} or
     * {@code {kind: text, text}}. Each is marked delivered. Files no longer there are left out,
     * and so are batches left empty.
     */
    public synchronized List<Map<String, Object>> drain() {
        List<Committed> committed = new ArrayList<>();
        for (File directory : batchFolders()) {
            Properties manifest = load(new File(directory, MANIFEST));
            long created = manifest == null ? -1 : number(manifest.getProperty("created_ms"));
            if (created >= 0) {
                committed.add(new Committed(directory, created, manifest));
            }
        }
        Collections.sort(committed, (a, b) -> a.created != b.created
                ? Long.compare(a.created, b.created)
                : a.directory.getName().compareTo(b.directory.getName()));

        List<Map<String, Object>> drained = new ArrayList<>();
        for (Committed batch : committed) {
            // A manifest that cannot be renamed is handed over again on the next drain: the Dart
            // side drops a batch id it has seen, while a batch stuck here would be lost.
            File manifest = new File(batch.directory, MANIFEST);
            if (!manifest.renameTo(new File(batch.directory, DELIVERED))) {
                System.err.println("SfmShare: a drained batch stays undelivered");
            }
            List<Map<String, Object>> items = itemsOf(batch);
            if (!items.isEmpty()) {
                Map<String, Object> out = new HashMap<>();
                out.put("id", batch.directory.getName());
                out.put("items", items);
                drained.add(out);
            }
        }
        return drained;
    }

    /** How many committed batches wait for a drain. */
    public int waiting() {
        int count = 0;
        for (File directory : batchFolders()) {
            if (new File(directory, MANIFEST).isFile()) {
                count++;
            }
        }
        return count;
    }

    /**
     * Deletes the batch folders unchanged for longer than {@link #RETENTION_MS}: what a process
     * death mid-copy, a share never drained, or an upload that never happened left behind.
     */
    public void sweep(long nowMs) {
        for (File directory : batchFolders()) {
            if (nowMs - directory.lastModified() > RETENTION_MS) {
                deleteTree(directory);
            }
        }
    }

    /**
     * A file name that stays inside its folder: / and NUL become _, surrounding whitespace goes,
     * an empty name, . or .. becomes "file", and a name over 255 UTF-8 bytes is cut short at a
     * whole character, keeping a short extension.
     */
    public static String sanitize(String name) {
        String clean = name == null ? "" : name.replace('/', '_').replace('\u0000', '_').trim();
        if (clean.isEmpty() || clean.equals(".") || clean.equals("..")) {
            return "file";
        }
        if (utf8Length(clean) <= MAX_NAME_BYTES) {
            return clean;
        }
        int dot = clean.lastIndexOf('.');
        String extension = dot > 0 && clean.length() - dot <= 16 ? clean.substring(dot) : "";
        int budget = MAX_NAME_BYTES - utf8Length(extension);
        StringBuilder cut = new StringBuilder();
        int end = clean.length() - extension.length();
        for (int i = 0; i < end; ) {
            int codePoint = clean.codePointAt(i);
            int bytes = utf8Length(new String(Character.toChars(codePoint)));
            if (budget < bytes) {
                break;
            }
            cut.appendCodePoint(codePoint);
            budget -= bytes;
            i += Character.charCount(codePoint);
        }
        return cut + extension;
    }

    /** Deletes a file, or a folder with everything in it. The inbox holds no symbolic links. */
    static void deleteTree(File file) {
        File[] children = file.listFiles();
        if (children != null) {
            for (File child : children) {
                deleteTree(child);
            }
        }
        if (!file.delete() && file.exists()) {
            System.err.println("SfmShare: a share inbox entry could not be deleted");
        }
    }

    private File[] batchFolders() {
        File[] folders = root.listFiles(File::isDirectory);
        return folders == null ? new File[0] : folders;
    }

    private static List<Map<String, Object>> itemsOf(Committed batch) {
        List<Map<String, Object>> items = new ArrayList<>();
        long count = Math.min(number(batch.manifest.getProperty("count")), MAX_ITEMS);
        for (int i = 0; i < count; i++) {
            Map<String, Object> item = itemOf(batch.manifest, i + ".", batch.directory);
            if (item != null) {
                items.add(item);
            }
        }
        return items;
    }

    private static Map<String, Object> itemOf(Properties manifest, String prefix, File directory) {
        String kind = manifest.getProperty(prefix + "kind");
        Map<String, Object> item = new HashMap<>();
        if ("text".equals(kind)) {
            String text = manifest.getProperty(prefix + "text", "");
            if (text.isEmpty()) {
                return null;
            }
            item.put("kind", "text");
            item.put("text", text);
            return item;
        }
        if ("file".equals(kind)) {
            String relative = manifest.getProperty(prefix + "file");
            File file = relative == null ? null : new File(directory, relative);
            if (file == null || !file.isFile()) {
                return null;
            }
            item.put("kind", "file");
            item.put("path", file.getAbsolutePath());
            item.put("name", file.getName());
            item.put("mime", manifest.getProperty(prefix + "mime", ""));
            item.put("size", file.length());
            item.put("modified_ms", file.lastModified());
            return item;
        }
        return null;
    }

    /** The manifest, or null when it is missing or damaged. */
    private static Properties load(File file) {
        if (!file.isFile()) {
            return null;
        }
        try (InputStream in = new FileInputStream(file)) {
            Properties properties = new Properties();
            properties.load(new InputStreamReader(in, StandardCharsets.UTF_8));
            return properties;
        } catch (IOException | IllegalArgumentException e) {
            return null;
        }
    }

    /** A non-negative number, or -1. */
    private static long number(String text) {
        try {
            long value = Long.parseLong(text == null ? "" : text.trim());
            return value < 0 ? -1 : value;
        } catch (NumberFormatException e) {
            return -1;
        }
    }

    private static int utf8Length(String text) {
        return text.getBytes(StandardCharsets.UTF_8).length;
    }

    private static final class Committed {
        final File directory;
        final long created;
        final Properties manifest;

        Committed(File directory, long created, Properties manifest) {
            this.directory = directory;
            this.created = created;
            this.manifest = manifest;
        }
    }

    /** One batch being filled. Its methods hold its lock, so any thread may use it. */
    public static final class Batch {
        public final String id;
        public final File directory;
        private final List<Map<String, String>> items = new ArrayList<>();

        Batch(String id, File directory) {
            this.id = id;
            this.directory = directory;
        }

        /**
         * Copies {@code source} (left open) into a folder of the item's own, named after its
         * position: equal names do not collide, and the longest name still fits.
         */
        public synchronized void addFile(InputStream source, String name, String mime)
                throws IOException {
            String shown = sanitize(name);
            String index = Integer.toString(items.size());
            File folder = new File(directory, index);
            try {
                if (!folder.isDirectory() && !folder.mkdirs()) {
                    throw new IOException("cannot create an item folder");
                }
                try (FileOutputStream out = new FileOutputStream(new File(folder, shown))) {
                    copy(source, out);
                    out.getFD().sync();
                }
            } catch (IOException e) {
                deleteTree(folder);
                throw e;
            }
            Map<String, String> item = new HashMap<>();
            item.put("kind", "file");
            // The staged file keeps the cleaned name, which is the name to upload with.
            item.put("file", index + "/" + shown);
            item.put("mime", mime == null ? "" : mime);
            items.add(item);
        }

        /** Empty text adds nothing. */
        public synchronized void addText(String text) {
            if (text == null || text.isEmpty()) {
                return;
            }
            Map<String, String> item = new HashMap<>();
            item.put("kind", "text");
            item.put("text", text);
            items.add(item);
        }

        public synchronized boolean isEmpty() {
            return items.isEmpty();
        }

        public synchronized int size() {
            return items.size();
        }

        /**
         * Writes the manifest last, through a temporary file and a rename: only then can
         * {@link ShareStore#drain} see the batch, and then whole.
         */
        public synchronized void commit(long nowMs) throws IOException {
            Properties manifest = new Properties();
            manifest.setProperty("created_ms", Long.toString(nowMs));
            manifest.setProperty("count", Integer.toString(items.size()));
            for (int i = 0; i < items.size(); i++) {
                for (Map.Entry<String, String> field : items.get(i).entrySet()) {
                    manifest.setProperty(i + "." + field.getKey(), field.getValue());
                }
            }
            File temporary = new File(directory, MANIFEST + ".tmp");
            try (FileOutputStream out = new FileOutputStream(temporary)) {
                Writer writer = new OutputStreamWriter(out, StandardCharsets.UTF_8);
                manifest.store(writer, null);
                writer.flush();
                out.getFD().sync();
            }
            if (!temporary.renameTo(new File(directory, MANIFEST))) {
                throw new IOException("cannot commit the batch");
            }
        }

        /** Deletes the batch's folder. */
        public void discard() {
            deleteTree(directory);
        }

        private static void copy(InputStream source, OutputStream target) throws IOException {
            byte[] buffer = new byte[64 * 1024];
            for (int read = source.read(buffer); read != -1; read = source.read(buffer)) {
                target.write(buffer, 0, read);
            }
        }
    }
}
