package app.lute.airgap.ui

import android.os.SystemClock
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AssistChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

// The app never opens the system keyboard: a keyboard app would see the
// passphrase and the recovery words. This one is drawn by the app, and
// every key press feeds its time into the entropy for new keys.

private enum class Layout { Lower, Upper, Symbols }

private val LETTERS = listOf("qwertyuiop", "asdfghjkl", "zxcvbnm")
private val SYMBOLS = listOf("1234567890", "-/:;()&@\"'", ".,?!#%*+=_")

/**
 * An on-screen keyboard. [lettersOnly] shows lower-case letters only, for
 * recovery words; [digitsOnly] shows the digits only, for numbers.
 */
@Composable
fun InAppKeyboard(
    onChar: (Char) -> Unit,
    onBackspace: () -> Unit,
    onDone: (() -> Unit)?,
    onTiming: (Long) -> Unit,
    lettersOnly: Boolean = false,
    doneLabel: String = "Done",
    digitsOnly: Boolean = false,
) {
    var layout by remember { mutableStateOf(Layout.Lower) }
    val rows = when {
        digitsOnly -> listOf(SYMBOLS[0])
        layout == Layout.Symbols -> SYMBOLS
        else -> LETTERS
    }
    fun press(action: () -> Unit) {
        onTiming(SystemClock.elapsedRealtimeNanos())
        action()
    }
    Column(
        Modifier.fillMaxWidth().background(MaterialTheme.colorScheme.surfaceVariant).padding(4.dp),
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        rows.forEachIndexed { i, row ->
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                if (i == 2 && !lettersOnly && !digitsOnly && layout != Layout.Symbols) {
                    Key(if (layout == Layout.Upper) "⇧" else "⇪", 1.5f) {
                        press { layout = if (layout == Layout.Upper) Layout.Lower else Layout.Upper }
                    }
                }
                row.forEach { c ->
                    val ch = if (layout == Layout.Upper) c.uppercaseChar() else c
                    Key(ch.toString(), 1f, tag = "key-$ch") { press { onChar(ch) } }
                }
                if (i == rows.lastIndex) Key("⌫", 1.5f, tag = "key-backspace") { press(onBackspace) }
            }
        }
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            if (!lettersOnly && !digitsOnly) {
                Key(if (layout == Layout.Symbols) "abc" else "?123", 1.5f) {
                    press { layout = if (layout == Layout.Symbols) Layout.Lower else Layout.Symbols }
                }
            }
            if (!digitsOnly) Key("space", 5f, tag = "key-space") { press { onChar(' ') } }
            if (onDone != null) Key(doneLabel, 2f, tag = "key-done") { press(onDone) }
        }
    }
}

@Composable
private fun RowScope.Key(label: String, weight: Float, tag: String? = null, onClick: () -> Unit) {
    Box(
        Modifier
            .weight(weight)
            .height(46.dp)
            .clip(RoundedCornerShape(6.dp))
            .background(MaterialTheme.colorScheme.surface)
            .clickable(onClick = onClick)
            .let { if (tag != null) it.testTag(tag) else it },
        contentAlignment = Alignment.Center,
    ) {
        Text(label, fontSize = if (label.length > 1) 14.sp else 18.sp)
    }
}

/** Shows typed text, masked unless the user chooses to see it. */
@Composable
fun EntryField(label: String, value: String, masked: Boolean, modifier: Modifier = Modifier) {
    var show by remember { mutableStateOf(false) }
    Column(modifier.fillMaxWidth()) {
        Text(label, style = MaterialTheme.typography.labelMedium)
        Row(
            Modifier
                .fillMaxWidth()
                .border(1.dp, MaterialTheme.colorScheme.outline, RoundedCornerShape(6.dp))
                .padding(horizontal = 12.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = (if (masked && !show) "•".repeat(value.length) else value) + "▏",
                modifier = Modifier.weight(1f).testTag("entry-$label"),
                fontFamily = Mono,
                fontSize = 18.sp,
            )
            if (masked) TextButton(onClick = { show = !show }) { Text(if (show) "Hide" else "Show") }
        }
    }
}

/**
 * Typing one recovery word, with suggestions from the word list. A word
 * is accepted when the core finds exactly one list word for what is typed.
 */
@OptIn(androidx.compose.foundation.layout.ExperimentalLayoutApi::class)
@Composable
fun WordInput(
    typed: String,
    suggestions: List<String>,
    onPick: (String) -> Unit,
) {
    FlowRow(Modifier.fillMaxWidth().padding(vertical = 4.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        suggestions.forEach { w ->
            AssistChip(onClick = { onPick(w) }, label = { Text(w, fontWeight = FontWeight.Medium) })
        }
        if (typed.isNotEmpty() && suggestions.isEmpty()) {
            Text("No word in the list starts with \"$typed\"", color = WarningRed, modifier = Modifier.padding(8.dp))
        }
    }
}
