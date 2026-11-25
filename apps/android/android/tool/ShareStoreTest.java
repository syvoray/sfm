// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
package com.syvoray.sfm;

import java.io.ByteArrayInputStream;
import java.io.File;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Objects;

/** Tests of ShareStore on a plain JDK; tool/test-share-store.sh compiles and runs them. */
public final class ShareStoreTest {
    private interface Case {
        void run(File root) throws Exception;
    }

    public static void main(String[] args) throws Exception {
        Map<String, Case> cases = new LinkedHashMap<>();
        cases.put("a committed batch is drained once, in the channel format",
                ShareStoreTest::drainsOnce);
        cases.put("nothing of a batch is drained before its commit",
                ShareStoreTest::nothingBeforeCommit);
        cases.put("a committed batch survives the process", ShareStoreTest::survivesTheProcess);
        cases.put("batches are drained oldest first", ShareStoreTest::oldestFirst);
        cases.put("each file has a folder of its own", ShareStoreTest::folderPerFile);
        cases.put("names are cleaned and cut to 255 bytes", ShareStoreTest::sanitizesNames);
        cases.put("a file no longer there is left out", ShareStoreTest::missingFiles);
        cases.put("the sweep deletes batches unchanged for a week", ShareStoreTest::sweeps);
        cases.put("a damaged or half-written manifest is skipped",
                ShareStoreTest::damagedManifests);
        cases.put("empty text adds nothing, and discard deletes the batch",
                ShareStoreTest::emptyAndDiscard);

        int failed = 0;
        for (Map.Entry<String, Case> test : cases.entrySet()) {
            File temporary = Files.createTempDirectory("share-store").toFile();
            try {
                test.getValue().run(new File(temporary, "share-inbox"));
                System.out.println("ok: " + test.getKey());
            } catch (Throwable error) {
                failed++;
                System.out.println("FAIL: " + test.getKey() + ": " + error);
            } finally {
                ShareStore.deleteTree(temporary);
            }
        }
        if (failed > 0) {
            System.out.println(failed + " of " + cases.size() + " tests failed");
            System.exit(1);
        }
        System.out.println("PASS: " + cases.size() + " tests");
    }

    private static void drainsOnce(File root) throws Exception {
        ShareStore store = new ShareStore(root);
        ShareStore.Batch batch = store.newBatch();
        batch.addFile(bytes("hello"), "a=b:c#d.txt", "text/plain");
        batch.addText("line 1\nline 2 = \u00e9 #x");
        equal(batch.size(), 2, "batch size");
        batch.commit(1000);
        equal(store.waiting(), 1, "waiting after the commit");

        List<Map<String, Object>> drained = store.drain();
        equal(drained.size(), 1, "batches");
        equal(drained.get(0).get("id"), batch.id, "batch id");
        List<?> items = (List<?>) drained.get(0).get("items");
        equal(items.size(), 2, "items");
        Map<?, ?> file = (Map<?, ?>) items.get(0);
        equal(file.get("kind"), "file", "kind");
        equal(file.get("name"), "a=b:c#d.txt", "name");
        equal(file.get("mime"), "text/plain", "mime");
        equal(file.get("size"), 5L, "size");
        check(file.get("modified_ms") instanceof Long, "modified_ms is a long");
        String path = (String) file.get("path");
        equal(read(new File(path)), "hello", "content");
        String inside = batch.directory.getAbsolutePath() + File.separator;
        check(path.startsWith(inside), "inside the batch");
        equal(items.get(1), text("line 1\nline 2 = \u00e9 #x"), "text item");

        equal(store.drain(), List.of(), "second drain");
        equal(store.waiting(), 0, "waiting after the drain");
        check(new File(batch.directory, ShareStore.DELIVERED).isFile(), "delivered");
        check(!new File(batch.directory, ShareStore.MANIFEST).exists(), "no manifest left");
        check(new File(path).isFile(), "the file stays for its upload");
    }

    private static void nothingBeforeCommit(File root) throws Exception {
        ShareStore store = new ShareStore(root);
        ShareStore.Batch batch = store.newBatch();
        batch.addFile(bytes("x"), "a.txt", "");
        equal(store.waiting(), 0, "waiting");
        equal(store.drain(), List.of(), "drain");
        batch.commit(5);
        equal(store.drain().size(), 1, "drain after the commit");
    }

    private static void survivesTheProcess(File root) throws Exception {
        ShareStore.Batch batch = new ShareStore(root).newBatch();
        batch.addText("shared before the process died");
        batch.commit(7);
        // A new process: a new store on the same folder.
        ShareStore later = new ShareStore(root);
        equal(later.waiting(), 1, "waiting");
        List<Map<String, Object>> drained = later.drain();
        equal(ids(drained), List.of(batch.id), "drained");
    }

    private static void oldestFirst(File root) throws Exception {
        ShareStore store = new ShareStore(root);
        ShareStore.Batch[] batches = new ShareStore.Batch[3];
        for (int i = 0; i < batches.length; i++) {
            batches[i] = store.newBatch();
            batches[i].addText("batch " + i);
        }
        // Folder names are random: sorted here, and dated against their order, so that only the
        // date gives the expected order; two batches of the same moment go by name.
        java.util.Arrays.sort(batches, (a, b) -> a.id.compareTo(b.id));
        batches[2].commit(1000);
        batches[0].commit(2000);
        batches[1].commit(2000);
        equal(ids(store.drain()), List.of(batches[2].id, batches[0].id, batches[1].id), "order");
    }

    private static void folderPerFile(File root) throws Exception {
        ShareStore store = new ShareStore(root);
        ShareStore.Batch batch = store.newBatch();
        // The longest name a file system takes still fits: no prefix is added to it.
        String longest = "n".repeat(251) + ".pdf";
        batch.addFile(bytes("one"), "same.txt", "");
        batch.addFile(bytes("two"), "same.txt", "");
        batch.addFile(bytes("three"), longest, "application/pdf");
        batch.commit(1);
        List<?> items = (List<?>) store.drain().get(0).get("items");
        equal(items.size(), 3, "items");
        List<String> contents = new ArrayList<>();
        for (Object item : items) {
            Map<?, ?> file = (Map<?, ?>) item;
            contents.add(read(new File((String) file.get("path"))));
        }
        equal(contents, List.of("one", "two", "three"), "contents");
        equal(((Map<?, ?>) items.get(1)).get("name"), "same.txt", "second name");
        equal(((Map<?, ?>) items.get(2)).get("name"), longest, "longest name");
        String staged = (String) ((Map<?, ?>) items.get(2)).get("path");
        equal(new File(staged).getName(), longest, "staged name");
    }

    private static void sanitizesNames(File root) {
        equal(ShareStore.sanitize("a/b"), "a_b", "slash");
        equal(ShareStore.sanitize("a\u0000b"), "a_b", "NUL");
        equal(ShareStore.sanitize("  x.txt \n"), "x.txt", "whitespace");
        for (String empty : new String[] {null, "", "  ", ".", ".."}) {
            equal(ShareStore.sanitize(empty), "file", "empty name " + empty);
        }
        // 2 bytes per letter: cut at a whole letter, under 255 bytes, keeping the extension.
        String cut = ShareStore.sanitize("\u00e9".repeat(200) + ".pdf");
        byte[] bytes = cut.getBytes(StandardCharsets.UTF_8);
        check(bytes.length <= 255, "bytes " + bytes.length);
        check(bytes.length >= 253, "cut no more than needed: " + bytes.length);
        equal(new String(bytes, StandardCharsets.UTF_8), cut, "whole letters");
        check(cut.endsWith(".pdf") && cut.startsWith("\u00e9\u00e9"), "kept extension: " + cut);
        // 4 bytes per character, as a surrogate pair in Java: never split.
        String emoji = ShareStore.sanitize("\uD83D\uDE00".repeat(100));
        int emojiBytes = emoji.getBytes(StandardCharsets.UTF_8).length;
        check(emojiBytes == 252, "four-byte characters: " + emojiBytes);
        check(emoji.equals("\uD83D\uDE00".repeat(63)), "no half character");
        // No extension worth keeping: a long tail after the last dot is part of the name.
        String tail = ShareStore.sanitize("a." + "b".repeat(300));
        equal(tail.getBytes(StandardCharsets.UTF_8).length, 255, "long tail");
    }

    private static void missingFiles(File root) throws Exception {
        ShareStore store = new ShareStore(root);
        ShareStore.Batch onlyFile = store.newBatch();
        onlyFile.addFile(bytes("gone"), "a.txt", "");
        onlyFile.commit(1);
        ShareStore.Batch withText = store.newBatch();
        withText.addFile(bytes("gone"), "b.txt", "");
        withText.addText("stays");
        withText.commit(2);
        ShareStore.deleteTree(new File(onlyFile.directory, "0"));
        ShareStore.deleteTree(new File(withText.directory, "0"));

        List<Map<String, Object>> drained = store.drain();
        equal(ids(drained), List.of(withText.id), "batches");
        equal(drained.get(0).get("items"), List.of(text("stays")), "items");
        equal(store.waiting(), 0, "both are delivered");
    }

    private static void sweeps(File root) throws Exception {
        ShareStore store = new ShareStore(root);
        long day = 24L * 3600 * 1000;
        long now = 100 * day;
        ShareStore.Batch old = store.newBatch();
        old.addText("old");
        old.commit(1);
        ShareStore.Batch oldUncommitted = store.newBatch();
        oldUncommitted.addFile(bytes("x"), "a.txt", "");
        ShareStore.Batch recent = store.newBatch();
        recent.addText("recent");
        recent.commit(2);
        // A week, to the minute.
        check(old.directory.setLastModified(now - 7 * day - 60_000), "set the date");
        check(oldUncommitted.directory.setLastModified(now - 7 * day - 60_000), "set the date");
        check(recent.directory.setLastModified(now - 7 * day + 60_000), "set the date");

        store.sweep(now);
        check(!old.directory.exists(), "the old batch is deleted");
        check(!oldUncommitted.directory.exists(), "the old uncommitted batch is deleted");
        check(recent.directory.isDirectory(), "the recent batch stays");
        equal(ids(store.drain()), List.of(recent.id), "drained");
        // A missing inbox is no error.
        new ShareStore(new File(root, "absent")).sweep(now);
    }

    private static void damagedManifests(File root) throws Exception {
        ShareStore store = new ShareStore(root);
        ShareStore.Batch garbage = store.newBatch();
        write(new File(garbage.directory, ShareStore.MANIFEST), "created_ms=x\n\\uZZZZ");
        ShareStore.Batch noDate = store.newBatch();
        write(new File(noDate.directory, ShareStore.MANIFEST),
                "created_ms=x\ncount=1\n0.kind=text\n0.text=no date\n");
        ShareStore.Batch halfWritten = store.newBatch();
        halfWritten.addText("never committed");
        write(new File(halfWritten.directory, ShareStore.MANIFEST + ".tmp"), "created_ms=1\n");
        ShareStore.Batch strangeItem = store.newBatch();
        write(new File(strangeItem.directory, ShareStore.MANIFEST),
                "created_ms=3\ncount=2\n0.kind=video\n1.kind=text\n1.text=fine\n");
        ShareStore.Batch good = store.newBatch();
        good.addText("good");
        good.commit(4);

        List<Map<String, Object>> drained = store.drain();
        equal(ids(drained), List.of(strangeItem.id, good.id), "batches");
        equal(drained.get(0).get("items"), List.of(text("fine")), "known items only");
    }

    private static void emptyAndDiscard(File root) throws Exception {
        ShareStore store = new ShareStore(root);
        ShareStore.Batch batch = store.newBatch();
        batch.addText("");
        batch.addText(null);
        check(batch.isEmpty(), "empty text adds nothing");
        batch.discard();
        check(!batch.directory.exists(), "discard deletes the folder");
        check(!new File(root, batch.id).exists(), "nothing left");
    }

    private static Map<String, String> text(String text) {
        return Map.of("kind", "text", "text", text);
    }

    private static void write(File file, String text) throws Exception {
        Files.write(file.toPath(), text.getBytes(StandardCharsets.UTF_8));
    }

    private static InputStream bytes(String text) {
        return new ByteArrayInputStream(text.getBytes(StandardCharsets.UTF_8));
    }

    private static String read(File file) throws Exception {
        return new String(Files.readAllBytes(file.toPath()), StandardCharsets.UTF_8);
    }

    private static List<Object> ids(List<Map<String, Object>> batches) {
        List<Object> ids = new ArrayList<>();
        for (Map<String, Object> batch : batches) {
            ids.add(batch.get("id"));
        }
        return ids;
    }

    private static void check(boolean ok, String what) {
        if (!ok) {
            throw new AssertionError(what);
        }
    }

    private static void equal(Object actual, Object expected, String what) {
        if (!Objects.equals(actual, expected)) {
            throw new AssertionError(
                    what + ": expected <" + expected + "> but was <" + actual + ">");
        }
    }
}
