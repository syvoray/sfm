// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
package com.syvoray.sfm

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Bundle
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel

class MainActivity : FlutterActivity() {
    // configureFlutterEngine runs inside super.onCreate, so this cannot be a plain property.
    private val shares by lazy { ShareIntake(applicationContext) }
    private var channel: MethodChannel? = null
    private var pendingMicrophone: MethodChannel.Result? = null

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        channel = MethodChannel(flutterEngine.dartExecutor.binaryMessenger, CHANNEL).apply {
            setMethodCallHandler { call, result ->
                when (call.method) {
                    "requestMicrophone" -> requestMicrophone(result)
                    // The drain reads the disk: in the background, answered on the main thread.
                    "drainShares" -> shares.drain { batches ->
                        runOnUiThread { result.success(batches) }
                    }
                    else -> result.notImplemented()
                }
            }
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // A recreated activity receives its original intent again; accept it only the first time.
        if (savedInstanceState == null) {
            shares.start()
            accept(intent)
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        accept(intent)
    }

    private fun accept(intent: Intent?) {
        if (intent == null) return
        shares.accept(intent) { runOnUiThread { channel?.invokeMethod("sharesAvailable", null) } }
    }

    private fun requestMicrophone(result: MethodChannel.Result) {
        val granted = checkSelfPermission(Manifest.permission.RECORD_AUDIO)
        if (granted == PackageManager.PERMISSION_GRANTED) {
            result.success(true)
            return
        }
        if (pendingMicrophone != null) {
            result.error("busy", "a microphone request is already open", null)
            return
        }
        pendingMicrophone = result
        requestPermissions(arrayOf(Manifest.permission.RECORD_AUDIO), MICROPHONE_REQUEST)
    }

    override fun onRequestPermissionsResult(
        requestCode: Int,
        permissions: Array<out String>,
        grantResults: IntArray,
    ) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        if (requestCode != MICROPHONE_REQUEST) return
        pendingMicrophone?.success(grantResults.firstOrNull() == PackageManager.PERMISSION_GRANTED)
        pendingMicrophone = null
    }

    private companion object {
        const val CHANNEL = "com.syvoray.sfm/native"
        const val MICROPHONE_REQUEST = 4711
    }
}
