package ai.bench.app.ui

import android.net.Uri
import android.webkit.JsPromptResult
import android.webkit.JsResult
import android.webkit.ValueCallback
import android.webkit.WebChromeClient
import android.webkit.WebView
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import ai.bench.app.ui.lab.PrimaryButton
import ai.bench.app.ui.lab.TonalButton
import ai.bench.app.ui.theme.Bench
import ai.bench.app.ui.theme.Space
import ai.bench.app.ui.theme.Type
import ai.bench.app.ui.theme.Weight

/**
 * The browser dialogs an App's page asks for: alert, confirm, prompt, the leave-page question
 * and the file picker. A WebView with no WebChromeClient drops them all: alert shows nothing
 * and confirm answers "cancel", so an App's "Approve" that asks first never goes through.
 * Each one waits for the person's answer, in the app's own dialog.
 */
class AppWebDialogs {
    sealed class Ask(val message: String) {
        class Alert(message: String, val result: JsResult) : Ask(message)
        class Confirm(message: String, val result: JsResult) : Ask(message)
        class Prompt(message: String, val default: String, val result: JsPromptResult) : Ask(message)
        class Leave(message: String, val result: JsResult) : Ask(message)
    }

    var ask by mutableStateOf<Ask?>(null)
    var files by mutableStateOf<FilePick?>(null)

    class FilePick(val callback: ValueCallback<Array<Uri>>, val types: Array<String>, val multiple: Boolean)

    val client = object : WebChromeClient() {
        override fun onJsAlert(view: WebView, url: String?, message: String?, result: JsResult): Boolean {
            ask = Ask.Alert(message.orEmpty(), result); return true
        }

        override fun onJsConfirm(view: WebView, url: String?, message: String?, result: JsResult): Boolean {
            ask = Ask.Confirm(message.orEmpty(), result); return true
        }

        override fun onJsPrompt(view: WebView, url: String?, message: String?, defaultValue: String?, result: JsPromptResult): Boolean {
            ask = Ask.Prompt(message.orEmpty(), defaultValue.orEmpty(), result); return true
        }

        override fun onJsBeforeUnload(view: WebView, url: String?, message: String?, result: JsResult): Boolean {
            ask = Ask.Leave(message.orEmpty(), result); return true
        }

        override fun onShowFileChooser(view: WebView, callback: ValueCallback<Array<Uri>>, params: FileChooserParams): Boolean {
            files?.callback?.onReceiveValue(null)
            files = FilePick(callback, params.acceptTypes.filter { it.isNotBlank() }.toTypedArray(),
                params.mode == FileChooserParams.MODE_OPEN_MULTIPLE)
            return true
        }
    }

    /** Answers whatever is still open, so a page never waits on a dialog that has gone. */
    fun cancelAll() {
        when (val a = ask) {
            is Ask.Prompt -> a.result.cancel()
            is Ask.Alert -> a.result.confirm()
            is Ask.Confirm -> a.result.cancel()
            is Ask.Leave -> a.result.cancel()
            null -> Unit
        }
        ask = null
        files?.callback?.onReceiveValue(null)
        files = null
    }
}

/** The dialogs, drawn in the app's theme. `name` is the App's, so the person knows who asks. */
@Composable
fun AppWebDialogHost(dialogs: AppWebDialogs, name: String) {
    val c = Bench.colors
    val pickMany = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris ->
        dialogs.files?.callback?.onReceiveValue(uris.toTypedArray())
        dialogs.files = null
    }
    val pickOne = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        dialogs.files?.callback?.onReceiveValue(uri?.let { arrayOf(it) })
        dialogs.files = null
    }
    val pick = dialogs.files
    LaunchedEffect(pick) {
        if (pick == null) return@LaunchedEffect
        val types = if (pick.types.isEmpty()) arrayOf("*/*") else pick.types
        if (pick.multiple) pickMany.launch(types) else pickOne.launch(types)
    }

    val a = dialogs.ask ?: return
    var text by remember(a) { mutableStateOf((a as? AppWebDialogs.Ask.Prompt)?.default ?: "") }
    fun done(ok: Boolean) {
        when (a) {
            is AppWebDialogs.Ask.Alert -> a.result.confirm()
            is AppWebDialogs.Ask.Confirm -> if (ok) a.result.confirm() else a.result.cancel()
            is AppWebDialogs.Ask.Leave -> if (ok) a.result.confirm() else a.result.cancel()
            is AppWebDialogs.Ask.Prompt -> if (ok) a.result.confirm(text) else a.result.cancel()
        }
        dialogs.ask = null
    }
    AlertDialog(
        onDismissRequest = { done(false) },
        containerColor = c.surface2,
        title = { Text(name, fontSize = Type.md, fontWeight = Weight.medium, color = c.text) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(Space.md)) {
                val words = if (a is AppWebDialogs.Ask.Leave && a.message.isBlank()) "Leave this page? Changes you made may not be saved." else a.message
                Text(words, fontSize = Type.sm, color = c.text)
                if (a is AppWebDialogs.Ask.Prompt) {
                    OutlinedTextField(value = text, onValueChange = { text = it }, singleLine = true, modifier = Modifier.fillMaxWidth())
                }
            }
        },
        confirmButton = {
            PrimaryButton(if (a is AppWebDialogs.Ask.Leave) "Leave" else "OK") { done(true) }
        },
        dismissButton = if (a is AppWebDialogs.Ask.Alert) null else ({ TonalButton("Cancel") { done(false) } }),
    )
}
