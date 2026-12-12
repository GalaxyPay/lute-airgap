package app.lute.airgap.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CheckboxDefaults
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.lute.airgap.DataReview
import app.lute.airgap.Field
import app.lute.airgap.Review
import app.lute.airgap.TxnStatus
import app.lute.airgap.Warning

/**
 * The request as the core reviewed it, one transaction to a page; a
 * sign-in is one page of its own (DataReviewContent). Next is
 * enabled once the page has been scrolled to its end and its danger
 * warnings acknowledged; cautions are shown and need nothing. The last page
 * holds the slide to sign, which needs every danger warning acknowledged.
 * Rejecting is always one tap. Each page can show the transaction raw.
 */
@OptIn(androidx.compose.foundation.layout.ExperimentalLayoutApi::class)
@Composable
fun ReviewContent(review: Review, onSign: (acknowledged: Int) -> Unit, onReject: () -> Unit) {
    review.data?.let {
        DataReviewContent(review, it, onSign, onReject)
        return
    }
    val brand = LocalBrand.current
    val n = review.txns.size
    var page by remember(review.id) { mutableIntStateOf(0) }
    // Pages scrolled to their end, acknowledged and shown raw.
    val seen = remember(review.id) { mutableStateMapOf<Int, Boolean>() }
    val acked = remember(review.id) { mutableStateMapOf<Int, Boolean>() }
    val raw = remember(review.id) { mutableStateMapOf<Int, Boolean>() }
    BackHandler(enabled = page > 0) { page-- }

    // The request's own warnings are on the first page, with its first
    // transaction.
    fun warningsOn(p: Int) = (if (p == 0) review.warnings else emptyList()) + review.txns[p].warnings
    fun needsAck(p: Int) = warningsOn(p).any { it.danger }

    val txn = review.txns[page]
    val warnings = warningsOn(page)
    val scroll = remember(review.id, page) { ScrollState(0) }
    // The page counts as read once its end has been in view: [0] is the
    // scrolling viewport, [1] the marker at the end of the page. Either
    // moving checks, so a page that fits is read as soon as it is laid out.
    val coords = remember(review.id, page) { arrayOfNulls<LayoutCoordinates>(2) }
    fun checkEnd() {
        val viewport = coords[0] ?: return
        val end = coords[1] ?: return
        if (!viewport.isAttached || !end.isAttached) return
        val bottom = viewport.localPositionOf(end, Offset(0f, end.size.height.toFloat())).y
        if (bottom <= viewport.size.height + 1f) seen[page] = true
    }
    val pageDone = seen[page] == true && (!needsAck(page) || acked[page] == true)
    val last = page == n - 1
    val allAcked = (0 until n).all { !needsAck(it) || acked[it] == true }
    // The core signs only when this is every danger warning in the request.
    fun acknowledged() = (0 until n).filter { acked[it] == true }.sumOf { p -> warningsOn(p).count { it.danger } }
    val canSlide = review.canSign && last && pageDone && allAcked

    Column(Modifier.fillMaxSize()) {
        // Reject, where the request is for, and how far along.
        Column(Modifier.padding(start = 4.dp, end = 16.dp, top = 4.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(Modifier.heightIn(min = 48.dp), verticalAlignment = Alignment.CenterVertically) {
                if (page > 0) {
                    TextButton(onClick = { page-- }, modifier = Modifier.testTag("previous")) {
                        ChevronLabel("Previous", FontWeight.SemiBold)
                    }
                } else {
                    Spacer(Modifier.width(12.dp))
                }
                Text(
                    "${review.network.name} · fee ${review.fee}",
                    Modifier.weight(1f).padding(horizontal = 4.dp),
                    style = MaterialTheme.typography.bodySmall,
                    color = if (review.network.known) brand.muted else brand.caution,
                    textAlign = TextAlign.Center,
                    maxLines = 2,
                )
                Text(
                    "${page + 1} of $n",
                    Modifier.testTag("position"),
                    fontWeight = FontWeight.Bold,
                )
            }
            Progress(n, page, Modifier.padding(start = 12.dp), danger = { needsAck(it) })
        }

        Column(
            Modifier
                .weight(1f)
                .fillMaxWidth()
                .onGloballyPositioned { coords[0] = it; checkEnd() }
                .verticalScroll(scroll)
                .padding(horizontal = 20.dp, vertical = 16.dp)
                .testTag("page"),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            if (page == 0) {
                Text(
                    "Check every detail against what you meant to do. " +
                        "${review.toSign} of ${review.total} ${plural(review.total, "transaction", "transactions")} " +
                        "to sign with keys on this phone. Request ${review.request}.",
                    style = MaterialTheme.typography.bodySmall,
                    color = brand.muted,
                )
            }
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    txn.kind.uppercase(),
                    Modifier.weight(1f),
                    style = MaterialTheme.typography.labelMedium,
                    fontWeight = FontWeight.SemiBold,
                    letterSpacing = 0.8.sp,
                    color = brand.muted,
                )
                if (txn.raw.isNotEmpty()) {
                    RawToggle(raw[page] == true) { raw[page] = it }
                }
            }
            Text(txn.headline, style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.Bold)
            FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                when (txn.status) {
                    TxnStatus.Sign -> Chip("This phone signs it", brand.accentSoft, brand.accent)
                    TxnStatus.NoKey -> Chip("Not signed: no key on this phone", brand.cautionSoft, brand.onCautionSoft)
                    TxnStatus.Context -> Chip("Context only: signed by someone else", MaterialTheme.colorScheme.surfaceVariant, MaterialTheme.colorScheme.onSurfaceVariant)
                }
                txn.group?.let { Chip("Group: ${it.position} of ${it.size}, all or none", MaterialTheme.colorScheme.surfaceVariant, MaterialTheme.colorScheme.onSurfaceVariant) }
            }
            Warnings(warnings, acked[page] == true) { acked[page] = it }
            if (raw[page] == true) RawView(txn.raw) else Fields(txn.fields)
            // Reaching this is reaching the end of the page.
            Spacer(Modifier.height(1.dp).testTag("page-end").onGloballyPositioned { coords[1] = it; checkEnd() })
        }

        Column(
            Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 8.dp, bottom = 16.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            HorizontalDivider(color = brand.border)
            val hint = when {
                seen[page] != true -> "Scroll to the end of this transaction to go on."
                needsAck(page) && acked[page] != true -> "Acknowledge the red warning to go on."
                last && !allAcked -> "Go back and acknowledge every red warning."
                else -> null
            }
            hint?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = brand.muted, modifier = Modifier.testTag("hint")) }
            // Reject is always here, one tap, beside Next or the slide.
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
                OutlinedButton(
                    onClick = onReject,
                    modifier = Modifier.height(56.dp).testTag("reject"),
                    border = BorderStroke(1.dp, brand.danger),
                    contentPadding = PaddingValues(horizontal = 16.dp),
                ) {
                    Text("Reject", color = brand.danger, fontWeight = FontWeight.SemiBold)
                }
                if (last) {
                    SlideToSign(
                        enabled = canSlide,
                        label = "Slide to sign ${review.toSign}",
                        onSigned = { onSign(acknowledged()) },
                        modifier = Modifier.weight(1f),
                    )
                } else {
                    PrimaryButton(
                        onClick = { page++ },
                        enabled = pageDone,
                        modifier = Modifier.weight(1f).height(56.dp).testTag("next"),
                    ) { Text("Next: transaction ${page + 2}") }
                }
            }
        }
    }
}

/**
 * A sign-in, on one page: what it is, the cautions, the message's fields or
 * the message raw. The slide is enabled once the page has been scrolled to
 * its end and any danger warning acknowledged.
 */
@Composable
private fun DataReviewContent(review: Review, data: DataReview, onSign: (acknowledged: Int) -> Unit, onReject: () -> Unit) {
    val brand = LocalBrand.current
    var seen by remember(review.id) { mutableStateOf(false) }
    var acked by remember(review.id) { mutableStateOf(false) }
    var raw by remember(review.id) { mutableStateOf(false) }
    val needsAck = review.warnings.any { it.danger }
    val scroll = remember(review.id) { ScrollState(0) }
    val coords = remember(review.id) { arrayOfNulls<LayoutCoordinates>(2) }
    fun checkEnd() {
        val viewport = coords[0] ?: return
        val end = coords[1] ?: return
        if (!viewport.isAttached || !end.isAttached) return
        val bottom = viewport.localPositionOf(end, Offset(0f, end.size.height.toFloat())).y
        if (bottom <= viewport.size.height + 1f) seen = true
    }
    val canSlide = review.canSign && seen && (!needsAck || acked)

    Column(Modifier.fillMaxSize()) {
        Column(
            Modifier
                .weight(1f)
                .fillMaxWidth()
                .onGloballyPositioned { coords[0] = it; checkEnd() }
                .verticalScroll(scroll)
                .padding(horizontal = 20.dp, vertical = 16.dp)
                .testTag("page"),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            Text(
                "Signing proves to the site that you hold this account's key. It moves no funds and is not a transaction. Request ${review.request}.",
                style = MaterialTheme.typography.bodySmall,
                color = brand.muted,
            )
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    "SIGN-IN",
                    Modifier.weight(1f),
                    style = MaterialTheme.typography.labelMedium,
                    fontWeight = FontWeight.SemiBold,
                    letterSpacing = 0.8.sp,
                    color = brand.muted,
                )
                if (data.raw.isNotEmpty()) RawToggle(raw) { raw = it }
            }
            Text(data.headline, style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.Bold)
            if (data.status == TxnStatus.Sign) {
                Chip("This phone signs it", brand.accentSoft, brand.accent)
            } else {
                Chip("Not signed: no key on this phone", brand.cautionSoft, brand.onCautionSoft)
            }
            Warnings(review.warnings, acked) { acked = it }
            if (raw) RawView(data.raw) else Fields(data.fields)
            Spacer(Modifier.height(1.dp).testTag("page-end").onGloballyPositioned { coords[1] = it; checkEnd() })
        }

        Column(
            Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 8.dp, bottom = 16.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            HorizontalDivider(color = brand.border)
            val hint = when {
                !seen -> "Scroll to the end of the sign-in to go on."
                needsAck && !acked -> "Acknowledge the red warning to go on."
                else -> null
            }
            hint?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = brand.muted, modifier = Modifier.testTag("hint")) }
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
                OutlinedButton(
                    onClick = onReject,
                    modifier = Modifier.height(56.dp).testTag("reject"),
                    border = BorderStroke(1.dp, brand.danger),
                    contentPadding = PaddingValues(horizontal = 16.dp),
                ) {
                    Text("Reject", color = brand.danger, fontWeight = FontWeight.SemiBold)
                }
                SlideToSign(
                    enabled = canSlide,
                    label = "Slide to sign in",
                    onSigned = { onSign(if (acked) review.warnings.count { it.danger } else 0) },
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}

private fun plural(n: Int, one: String, many: String) = if (n == 1) one else many

/** One segment per transaction: done and current ones filled, red where a danger warning is. */
@Composable
private fun Progress(n: Int, page: Int, modifier: Modifier, danger: (Int) -> Boolean) {
    val brand = LocalBrand.current
    Row(modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(if (n > 12) 2.dp else 6.dp)) {
        for (i in 0 until n) {
            val color = when {
                i > page -> brand.border
                danger(i) -> brand.danger
                else -> brand.fill
            }
            Box(Modifier.weight(1f).height(4.dp).clip(RoundedCornerShape(2.dp)).background(color))
        }
    }
}

@Composable
private fun Chip(text: String, background: Color, color: Color) {
    Text(
        text,
        Modifier.clip(RoundedCornerShape(50)).background(background).padding(horizontal = 10.dp, vertical = 5.dp),
        style = MaterialTheme.typography.labelMedium,
        fontWeight = FontWeight.SemiBold,
        color = color,
    )
}

/** Show raw / Show summary, as Lute's review has. */
@Composable
private fun RawToggle(on: Boolean, onChange: (Boolean) -> Unit) {
    val brand = LocalBrand.current
    val colors = MaterialTheme.colorScheme
    Text(
        if (on) "Show summary" else "Show raw",
        Modifier
            .clip(RoundedCornerShape(50))
            .then(if (on) Modifier.background(colors.onSurface) else Modifier.border(1.dp, colors.outline, RoundedCornerShape(50)))
            .toggleable(value = on, role = Role.Switch, onValueChange = onChange)
            .padding(horizontal = 14.dp, vertical = 8.dp)
            .testTag("raw-toggle"),
        style = MaterialTheme.typography.labelMedium,
        fontWeight = FontWeight.SemiBold,
        color = if (on) colors.surface else brand.muted,
    )
}

/**
 * Danger warnings in red, with one acknowledgement for the page; cautions
 * in amber, with none. Both stay in the raw view.
 */
@Composable
private fun Warnings(warnings: List<Warning>, acknowledged: Boolean, onAcknowledge: (Boolean) -> Unit) {
    val brand = LocalBrand.current
    val dangers = warnings.filter { it.danger }
    val cautions = warnings.filterNot { it.danger }
    if (dangers.isNotEmpty()) {
        Column(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(14.dp)).background(brand.dangerSoft).padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            dangers.forEach { WarningLine(it.text, brand.danger, brand.onDangerSoft) }
            Row(
                Modifier
                    .fillMaxWidth()
                    .toggleable(value = acknowledged, role = Role.Checkbox, onValueChange = onAcknowledge)
                    .testTag("acknowledge"),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Checkbox(
                    checked = acknowledged,
                    onCheckedChange = null,
                    colors = CheckboxDefaults.colors(checkedColor = brand.danger, uncheckedColor = brand.danger),
                )
                Spacer(Modifier.width(8.dp))
                Text(
                    if (dangers.size == 1) "I understand this warning" else "I understand these warnings",
                    color = brand.onDangerSoft,
                    fontWeight = FontWeight.SemiBold,
                )
            }
        }
    }
    if (cautions.isNotEmpty()) {
        Column(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(14.dp)).background(brand.cautionSoft).padding(14.dp).testTag("cautions"),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            cautions.forEach { WarningLine(it.text, brand.caution, brand.onCautionSoft) }
        }
    }
}

@Composable
private fun WarningLine(text: String, iconColor: Color, color: Color) {
    Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
        Icon(AppIcons.Alert, contentDescription = null, tint = iconColor, modifier = Modifier.size(20.dp))
        Text(text, color = color, style = MaterialTheme.typography.bodyMedium)
    }
}

@Composable
private fun Fields(fields: List<Field>) {
    val brand = LocalBrand.current
    Column {
        fields.forEachIndexed { i, f ->
            if (i > 0) HorizontalDivider(color = brand.border)
            FieldRow(f)
        }
    }
}

/** Addresses and long values under their label, in full; short ones beside it. */
@Composable
private fun FieldRow(f: Field) {
    val brand = LocalBrand.current
    if (f.address || f.value.length > 28) {
        Column(Modifier.fillMaxWidth().padding(vertical = 10.dp), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(f.label, style = MaterialTheme.typography.labelMedium, color = brand.muted)
                if (f.name.isNotEmpty()) {
                    // An account on this phone: its name, beside the label.
                    Text(
                        " · ${f.name}",
                        style = MaterialTheme.typography.labelLarge,
                        fontWeight = FontWeight.SemiBold,
                        modifier = Modifier.testTag("own-name"),
                    )
                    Text(" on this phone", style = MaterialTheme.typography.labelMedium, color = brand.muted)
                }
            }
            Text(
                f.value,
                fontFamily = if (f.address) Mono else null,
                style = if (f.address) MaterialTheme.typography.bodySmall.copy(lineHeight = 18.sp) else MaterialTheme.typography.bodyMedium,
            )
        }
    } else {
        Row(Modifier.fillMaxWidth().padding(vertical = 10.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(f.label, Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium, color = brand.muted)
            Spacer(Modifier.width(12.dp))
            Text(f.value, style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.Medium, textAlign = TextAlign.End)
        }
    }
}

/** The transaction as the core printed it: ASCII JSON, shown as is. */
@Composable
private fun RawView(raw: String) {
    val colors = MaterialTheme.colorScheme
    Box(
        Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(12.dp))
            .background(colors.surfaceVariant)
            .border(1.dp, LocalBrand.current.border, RoundedCornerShape(12.dp))
            .horizontalScroll(rememberScrollState())
            .padding(14.dp)
            .testTag("raw"),
    ) {
        Text(raw, fontFamily = Mono, style = MaterialTheme.typography.bodySmall.copy(lineHeight = 18.sp), softWrap = false)
    }
}
