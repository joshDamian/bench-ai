package ai.bench.app

import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.core.content.IntentCompat
import ai.bench.app.ui.BenchRoot
import kotlinx.coroutines.flow.MutableStateFlow

class MainActivity : ComponentActivity() {
    /** A session a notification asked to open. */
    private val openSession = MutableStateFlow<String?>(null)

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        handle(intent)
        setContent { BenchRoot(openSession) }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        handle(intent)
    }

    private fun handle(intent: Intent?) {
        intent ?: return
        intent.getStringExtra(Notifier.EXTRA_SESSION)?.let { openSession.value = it }
        // Debug builds: made-up conversations on a System, for screenshots (ui/lab/Preview.kt).
        if (intent.hasExtra("lab_preview")) {
            ai.bench.app.ui.lab.LabPreview.on = intent.getBooleanExtra("lab_preview", false)
            ai.bench.app.ui.lab.LabPreview.appsPaused = intent.getIntExtra("lab_preview_paused", 2)
            ai.bench.app.ui.lab.LabPreview.install(this)
        }
        if (intent.getBooleanExtra(Notifier.EXTRA_WATCH, false)) BenchApp.instance.requestWatch.value = true
        if (intent.getBooleanExtra(SystemReach.EXTRA_NEW, false)) BenchApp.instance.requestNew.value = true
        when (intent.action) {
            Intent.ACTION_SEND -> {
                val uri = IntentCompat.getParcelableExtra(intent, Intent.EXTRA_STREAM, Uri::class.java)
                if (uri != null) BenchApp.instance.pendingShare.value = listOf(uri)
                else intent.getStringExtra(Intent.EXTRA_TEXT)?.takeIf { it.isNotBlank() }?.let { BenchApp.instance.pendingText.value = it }
            }
            Intent.ACTION_SEND_MULTIPLE -> {
                val uris = IntentCompat.getParcelableArrayListExtra(intent, Intent.EXTRA_STREAM, Uri::class.java).orEmpty()
                if (uris.isNotEmpty()) BenchApp.instance.pendingShare.value = uris
            }
        }
    }

    companion object {
        val needsNotificationPermission = Build.VERSION.SDK_INT >= 33
    }
}
