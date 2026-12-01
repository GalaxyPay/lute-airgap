package app.lute.airgap.ui

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import app.lute.airgap.Field
import app.lute.airgap.Review
import app.lute.airgap.Txn
import app.lute.airgap.TxnStatus

/** An address in groups of four, to compare character by character. */
fun grouped(addr: String) = addr.chunked(4).joinToString(" ")

/**
 * The request as the core reviewed it, one card per transaction. Signing
 * is a slide, enabled only once every card has been scrolled into view,
 * and, when the core asks for care, once the warnings are acknowledged.
 * Rejecting is always one tap.
 */
@Composable
fun ReviewContent(review: Review, onSign: () -> Unit, onReject: () -> Unit) {
    val list = rememberLazyListState()
    // The cards are items 1..n, after the overview; the decision is last.
    val lastCard = review.txns.size
    var seenAll by remember(review.id) { mutableStateOf(false) }
    var acknowledged by remember(review.id) { mutableStateOf(false) }
    LaunchedEffect(list, review.id) {
        snapshotFlow { list.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: -1 }
            .collect { if (it >= lastCard) seenAll = true }
    }
    val canSlide = review.canSign && seenAll && (!review.needsCare || acknowledged)

    LazyColumn(
        state = list,
        modifier = Modifier.fillMaxSize().testTag("review-list"),
        contentPadding = PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item { Overview(review) }
        itemsIndexed(review.txns) { i, t -> TxnCard(i + 1, review.txns.size, t) }
        item {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                if (review.needsCare) {
                    Text(
                        "This request raised ${review.flagged} ${if (review.flagged == 1) "warning" else "warnings"}. " +
                            "Sign only if you understand and intend each one.",
                        color = WarningRed,
                        fontWeight = FontWeight.Medium,
                    )
                    (review.warnings + review.txns.flatMap { it.warnings }).forEach { Text("! $it", color = WarningRed) }
                    Row(
                        Modifier.fillMaxWidth().clickable { acknowledged = !acknowledged }.testTag("acknowledge"),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Checkbox(checked = acknowledged, onCheckedChange = { acknowledged = it })
                        Text("I have read these warnings")
                    }
                }
                // This item comes after every card, and a lazy list only
                // composes it once scrolled to; seenAll is a backstop.
                SlideToSign(
                    enabled = canSlide,
                    label = "Slide to sign ${review.toSign} ${if (review.toSign == 1) "transaction" else "transactions"}",
                    onSigned = onSign,
                )
                OutlinedButton(onClick = onReject, modifier = Modifier.fillMaxWidth().testTag("reject")) {
                    Text("Reject")
                }
                Spacer(Modifier.height(24.dp))
            }
        }
    }
}

@Composable
private fun Overview(review: Review) {
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text("Review the request", style = MaterialTheme.typography.headlineSmall)
        Text("This screen is the one to trust. Check every detail against what you meant to do.")
        Spacer(Modifier.height(8.dp))
        Labelled("Network", review.network.name, color = if (review.network.known) null else CautionAmber)
        Labelled("To sign", "${review.toSign} of ${review.total}, with keys on this phone")
        Labelled("Total fee", review.fee)
        Labelled("Request", review.request, mono = true)
        review.warnings.forEach { Text("! $it", color = WarningRed, fontWeight = FontWeight.Medium) }
    }
}

@Composable
private fun TxnCard(n: Int, of: Int, t: Txn) {
    val border = when {
        t.warnings.isNotEmpty() -> BorderStroke(2.dp, WarningRed)
        else -> null
    }
    Card(
        modifier = Modifier.fillMaxWidth().testTag("txn-$n"),
        border = border,
        colors = CardDefaults.cardColors(),
    ) {
        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text("Transaction $n of $of: ${t.kind}", style = MaterialTheme.typography.labelLarge)
            Text(t.headline, style = MaterialTheme.typography.titleMedium)
            when (t.status) {
                TxnStatus.Sign -> Text("This phone will sign it.", color = MaterialTheme.colorScheme.primary)
                TxnStatus.NoKey -> Text("Will NOT be signed: no key on this phone for its signer.", color = CautionAmber)
                TxnStatus.Context -> Text("Shown for context only. It is signed by someone else.", style = MaterialTheme.typography.bodySmall)
            }
            t.group?.let {
                Text(
                    "Part ${it.position} of ${it.size} in an atomic group: all of them happen, or none.",
                    style = MaterialTheme.typography.bodySmall,
                )
            }
            t.warnings.forEach { Text("! $it", color = WarningRed, fontWeight = FontWeight.Medium) }
            t.fields.forEach { FieldRow(it) }
        }
    }
}

@Composable
private fun FieldRow(f: Field) {
    if (f.address) {
        Column {
            Text(f.label, style = MaterialTheme.typography.labelMedium)
            Text(grouped(f.value), fontFamily = Mono)
        }
    } else {
        Labelled(f.label, f.value)
    }
}

@Composable
private fun Labelled(label: String, value: String, mono: Boolean = false, color: androidx.compose.ui.graphics.Color? = null) {
    Column {
        Text(label, style = MaterialTheme.typography.labelMedium)
        Text(
            value,
            fontFamily = if (mono) Mono else null,
            color = color ?: MaterialTheme.colorScheme.onSurface,
        )
    }
}
