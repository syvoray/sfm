// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
package com.syvoray.sfm

import android.content.ContentResolver
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Parcelable
import android.provider.OpenableColumns
import android.util.Log
import java.io.File
import java.io.IOException
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors

/** Files and text shared to the app (ACTION_SEND, ACTION_SEND_MULTIPLE), copied into the share
 *  inbox on disk ([ShareStore]) and drained from there by the Dart side (channel format of
 *  sfm_platform). One background thread for the whole process does every disk step in order. */
class ShareIntake(private val context: Context) {
    // Not the cache: Android may empty that one before the app has uploaded the files. Not backed
    // up nor moved to another device either.
    private val store = ShareStore(File(context.noBackupFilesDir, "share-inbox"))

    /** At a fresh start: deletes old batches and logs how many wait from an earlier run. */
    fun start() {
        worker.execute {
            store.sweep(System.currentTimeMillis())
            val waiting = store.waiting()
            if (waiting > 0) Log.i(TAG, "$waiting batch(es) waiting")
        }
    }

    /** Copies the items of an ACTION_SEND or ACTION_SEND_MULTIPLE intent in the background,
     *  commits them as one batch and calls [onQueued] on the background thread. */
    fun accept(intent: Intent, onQueued: () -> Unit) {
        if (intent.action != Intent.ACTION_SEND && intent.action != Intent.ACTION_SEND_MULTIPLE) {
            return
        }
        // Reopened from Recents, the activity gets the intent of its first start again.
        if ((intent.flags and Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY) != 0) {
            Log.i(TAG, "ignored a share reopened from Recents")
            return
        }
        val uris = urisOf(intent)
        // Styled text arrives as a CharSequence that is no String: getStringExtra would drop it.
        val text = intent.getCharSequenceExtra(Intent.EXTRA_TEXT)?.toString()
        val type = intent.type
        worker.execute { save(uris, text, type, onQueued) }
    }

    /** Every committed batch, oldest first, given to [reply] on the background thread. */
    fun drain(reply: (List<Map<String, Any>>) -> Unit) {
        worker.execute { reply(store.drain()) }
    }

    private fun save(uris: List<Uri>, text: String?, type: String?, onQueued: () -> Unit) {
        val batch = try {
            store.newBatch()
        } catch (e: IOException) {
            Log.w(TAG, "a share could not be saved")
            return
        }
        val (foreign, refused) = uris.partition(::isForeignContent)
        if (refused.isNotEmpty()) Log.w(TAG, "refused ${refused.size} item(s)")
        foreign.forEach { copy(it, batch, type) }
        if (!text.isNullOrEmpty()) batch.addText(text)
        if (batch.isEmpty) {
            batch.discard()
            return
        }
        try {
            batch.commit(System.currentTimeMillis())
        } catch (e: IOException) {
            Log.w(TAG, "a share could not be saved")
            batch.discard()
            return
        }
        // Only counts: nothing of what was shared reaches the log.
        Log.i(TAG, "queued ${batch.size()} item(s)")
        onQueued()
    }

    /** Only content:// streams of other apps. A file:// path, or a URI of one of this app's own
     *  providers, would have the app copy with its own rights what the sender may not read. */
    private fun isForeignContent(uri: Uri): Boolean {
        if (uri.scheme != ContentResolver.SCHEME_CONTENT) return false
        val authority = uri.authority ?: return false
        val provider = try {
            @Suppress("DEPRECATION")
            context.packageManager.resolveContentProvider(authority, 0)
        } catch (e: Exception) {
            null
        }
        return provider?.packageName != context.packageName
    }

    /** The streams of the intent, from its clip data and EXTRA_STREAM, each once. */
    private fun urisOf(intent: Intent): List<Uri> {
        val uris = LinkedHashSet<Uri>()
        intent.clipData?.let { clip ->
            for (i in 0 until clip.itemCount) clip.getItemAt(i).uri?.let(uris::add)
        }
        // The typed getters came with Android 13 but fail there on some extras; IntentCompat
        // takes them from Android 14 on, as here.
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            intent.getParcelableExtra(Intent.EXTRA_STREAM, Uri::class.java)?.let(uris::add)
            intent.getParcelableArrayListExtra(Intent.EXTRA_STREAM, Uri::class.java)
                ?.let(uris::addAll)
        } else {
            @Suppress("DEPRECATION")
            (intent.getParcelableExtra<Parcelable>(Intent.EXTRA_STREAM) as? Uri)?.let(uris::add)
            @Suppress("DEPRECATION")
            intent.getParcelableArrayListExtra<Parcelable>(Intent.EXTRA_STREAM)
                ?.filterIsInstance<Uri>()?.let(uris::addAll)
        }
        return uris.toList()
    }

    /** Copies one stream into [batch]; a stream that cannot be read is left out. */
    private fun copy(uri: Uri, batch: ShareStore.Batch, type: String?) {
        try {
            val resolver = context.contentResolver
            val input = resolver.openInputStream(uri) ?: throw IOException("no stream")
            input.use { batch.addFile(it, displayName(uri), resolver.getType(uri) ?: type ?: "") }
        } catch (e: Exception) {
            Log.w(TAG, "a shared item could not be copied")
        }
    }

    /** The provider's display name, else the URI's last segment ([ShareStore.sanitize] cleans
     *  it). */
    private fun displayName(uri: Uri): String? {
        val fromProvider = try {
            val columns = arrayOf(OpenableColumns.DISPLAY_NAME)
            context.contentResolver.query(uri, columns, null, null, null)
                ?.use { cursor -> if (cursor.moveToFirst()) cursor.getString(0) else null }
        } catch (e: Exception) {
            null
        }
        return fromProvider ?: uri.lastPathSegment
    }

    private companion object {
        const val TAG = "SfmShare"

        /** One for the process, so that a recreated activity's intake waits for the last one's
         *  copies before it drains. */
        val worker: ExecutorService = Executors.newSingleThreadExecutor()
    }
}
