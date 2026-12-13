package app.lute.airgap.ui

import android.content.Intent
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.sp
import app.lute.airgap.R
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.heightIn
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.platform.testTag
import androidx.compose.runtime.DisposableEffect
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import app.lute.airgap.AUTO_LOCKS
import app.lute.airgap.Account
import app.lute.airgap.App
import app.lute.airgap.Level
import app.lute.airgap.NewKey
import app.lute.airgap.Policy
import app.lute.airgap.Screen
import app.lute.airgap.UpdateInfo
import app.lute.airgap.readUpdate
import kotlinx.coroutines.delay
import java.security.MessageDigest

/** The whole app: the current screen, a busy overlay and messages. */
/**
 * Opens the network settings when the phone is not offline: airplane mode
 * off, or a network connected (Wi-Fi turned back on in airplane mode, say).
 */
@Composable
private fun NetworkButton(app: App) {
    val label = when {
        !app.airplaneOn -> "Turn on airplane mode"
        app.connected -> "Turn off Wi-Fi and mobile data"
        else -> return
    }
    PrimaryButton(onClick = { app.device.openNetworkSettings() }) { Text(label) }
}

/** On every screen of the dev build, which takes any passphrase. */
@Composable
private fun DevBanner() {
    Text(
        "Dev build: any passphrase works. Test keys only.",
        Modifier.fillMaxWidth().background(Color(0xFFB00020)).padding(horizontal = 16.dp, vertical = 6.dp),
        color = Color.White,
        style = MaterialTheme.typography.labelLarge,
    )
}

@Composable
fun AppRoot(app: App) {
    LaunchedEffect(Unit) {
        while (true) {
            delay(5_000)
            app.poll()
        }
    }
    BackHandler(enabled = back(app.screen) != null) { back(app.screen)?.let { it(app) } }
    // The screen stays on while the keys are open, so the app's auto-lock
    // decides when they lock: turning the screen off locks them, and the
    // phone's own screen timeout cannot be changed in tier 2.
    val view = LocalView.current
    val keysOpen = app.screen.needsKeys
    DisposableEffect(keysOpen) {
        view.keepScreenOn = keysOpen
        onDispose { view.keepScreenOn = false }
    }
    Surface(Modifier.fillMaxSize(), color = MaterialTheme.colorScheme.background) {
        Column(Modifier.fillMaxSize().safeDrawingPadding()) {
          if (app.backend.devBuild()) DevBanner()
          Box(Modifier.fillMaxWidth().weight(1f)) {
            when (val s = app.screen) {
                Screen.Welcome -> Welcome(app)
                Screen.NewPassphrase -> NewPassphrase(app)
                is Screen.Unlock -> Unlock(app, s.note)
                Screen.Home -> Home(app)
                is Screen.ChooseType -> ChooseType(app, s.restoring)
                is Screen.ShowWords -> ShowWords(app, s.key)
                is Screen.Quiz -> Quiz(app, s.key)
                is Screen.NameNewKey -> NameEntry(app, "Name the account", "") { app.saveNewKey(s.key, s.answers, it) }
                is Screen.RestoreWords -> RestoreWords(app, s.type)
                is Screen.RestoreConfirm -> RestoreConfirm(app, s.type, s.words, s.preview)
                is Screen.RestorePath -> RestorePath(app, s.words)
                is Screen.AccountDetail -> AccountDetail(app, s.account)
                is Screen.DeriveNumbers -> DeriveNumbers(app, s)
                is Screen.Rename -> NameEntry(app, "Rename", s.account.name) { app.rename(s.account, it) }
                is Screen.Delete -> DeleteAccount(app, s.account)
                is Screen.PhrasePassphrase -> PhrasePassphrase(app, s.account)
                is Screen.Phrase -> ShownPhrase(app, s.account, s.words)
                Screen.Export -> Export(app)
                Screen.Scan -> Scan(app)
                is Screen.Reviewing -> ReviewContent(s.review, onSign = { app.sign(s.review, it) }, onReject = { app.reject(s.review) })
                is Screen.Signed -> Signed(app, s.bytes, s.count, s.signIn)
                Screen.Settings -> SettingsScreen(app)
                Screen.ChangePassphrase -> ChangePassphrase(app)
                Screen.Status -> Status(app)
                Screen.Release -> ReleasePhone(app)
                Screen.LockHelp -> LockHelp(app)
                Screen.Update -> UpdateScreen(app)
                is Screen.UpdateReady -> UpdateReady(app, s.update)
                is Screen.Installing -> Installing(app, s.version)
            }
            app.busy?.let { Busy(it) }
          }
        }
    }
    // A dialog is a window of its own: its touches do not pass through
    // MainActivity.dispatchTouchEvent, so the refusal of touches under an
    // overlay or from an external device does not cover it. Dialogs here
    // only dismiss a message or leave a screen; nothing that signs, shows
    // a phrase or changes keys may be put in one.
    app.message?.let { text ->
        AlertDialog(
            onDismissRequest = { app.message = null },
            confirmButton = { TextButton(onClick = { app.message = null }) { Text("OK") } },
            text = { Text(text) },
        )
    }
}

/** Where Back goes from each screen; null leaves it to Android. */
private fun back(s: Screen): ((App) -> Unit)? = when (s) {
    Screen.NewPassphrase -> { a -> a.go(Screen.Welcome) }
    is Screen.ChooseType, Screen.Export, Screen.Scan, Screen.Status, is Screen.AccountDetail,
    is Screen.RestoreWords, is Screen.Signed -> { a -> a.go(Screen.Home) }
    is Screen.ShowWords -> { a -> a.discardNewKey() }
    is Screen.Quiz -> { a -> a.go(Screen.ShowWords(s.key)) }
    is Screen.NameNewKey -> { a -> a.go(Screen.Quiz(s.key)) }
    is Screen.RestoreConfirm -> { a -> a.go(Screen.RestoreWords(s.type)) }
    // RestorePath asks before leaving, with its own BackHandler.
    is Screen.RestorePath -> { a -> a.go(Screen.RestoreWords("xhd")) }
    is Screen.Rename -> { a -> a.go(Screen.AccountDetail(s.account)) }
    is Screen.DeriveNumbers -> { a -> a.go(Screen.AccountDetail(s.parent)) }
    is Screen.Delete -> { a -> a.go(Screen.AccountDetail(s.account)) }
    is Screen.PhrasePassphrase -> { a -> a.go(Screen.AccountDetail(s.account)) }
    is Screen.Phrase -> { a -> a.go(Screen.AccountDetail(s.account)) }
    is Screen.Reviewing -> { a -> a.reject(s.review) }
    Screen.Settings -> { a -> a.go(Screen.Status) }
    Screen.ChangePassphrase -> { a -> a.go(Screen.Settings) }
    Screen.Release -> { a -> a.backToStatus() }
    Screen.LockHelp -> { a -> a.go(Screen.Unlock()) }
    Screen.Update, is Screen.UpdateReady -> { a -> a.backToStatus() }
    else -> null
}

@Composable
private fun Busy(label: String) {
    Box(
        Modifier
            .fillMaxSize()
            .background(Color.Black.copy(alpha = 0.45f))
            // Swallows taps while the core works.
            .clickable(interactionSource = remember { MutableInteractionSource() }, indication = null) {},
        contentAlignment = Alignment.Center,
    ) {
        Card {
            Row(Modifier.padding(20.dp), verticalAlignment = Alignment.CenterVertically) {
                CircularProgressIndicator()
                Spacer(Modifier.width(16.dp))
                Text("$label…")
            }
        }
    }
}

/** A screen's main action, shown beside Back at the bottom. */
private class PageAction(val label: String, val enabled: Boolean = true, val onClick: () -> Unit)

/**
 * A scrolling page with a title. Back, and the page's main action if it
 * has one, sit at the bottom, within reach of a thumb.
 */
@Composable
private fun Page(
    title: String,
    onBack: (() -> Unit)? = null,
    action: PageAction? = null,
    /** Icon buttons at the right of the title. */
    titleActions: @Composable RowScope.() -> Unit = {},
    content: @Composable ColumnScope.() -> Unit,
) {
    Column(Modifier.fillMaxSize()) {
        Row(
            Modifier.fillMaxWidth().padding(start = 20.dp, end = 8.dp, top = 8.dp, bottom = 4.dp).heightIn(min = 48.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                title,
                Modifier.weight(1f),
                style = MaterialTheme.typography.headlineSmall,
                fontWeight = FontWeight.Bold,
            )
            titleActions()
        }
        Column(
            Modifier.weight(1f).fillMaxWidth().verticalScroll(rememberScrollState()).padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
            content = content,
        )
        if (onBack != null || action != null) {
            HorizontalDivider(color = LocalBrand.current.border)
            Row(
                Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                if (onBack != null) {
                    OutlinedButton(
                        onClick = onBack,
                        modifier = (if (action == null) Modifier.weight(1f) else Modifier.width(112.dp)).height(52.dp).testTag("back"),
                    ) { ChevronLabel("Back") }
                }
                if (action != null) {
                    PrimaryButton(
                        onClick = action.onClick,
                        enabled = action.enabled,
                        modifier = Modifier.weight(1f).height(52.dp).testTag("page-action"),
                    ) { Text(action.label) }
                }
            }
        }
    }
}

/** A title and text above, the in-app keyboard below. */
@Composable
private fun KeyboardPage(
    title: String,
    onBack: (() -> Unit)?,
    keyboard: @Composable () -> Unit,
    titleActions: @Composable RowScope.() -> Unit = {},
    content: @Composable ColumnScope.() -> Unit,
) {
    Column(Modifier.fillMaxSize()) {
        Box(Modifier.weight(1f)) { Page(title, onBack, titleActions = titleActions, content = content) }
        keyboard()
    }
}

// ----- first start, unlock ----------------------------------------------

@Composable
private fun Welcome(app: App) = Page("Welcome to Lute Airgap", action = PageAction("Get started") { app.go(Screen.NewPassphrase) }) {
    LuteBanner(app.backend.version())
    Text("This phone becomes an offline signing device for Lute Airgap accounts.")
    Text("It stays offline", fontWeight = FontWeight.Bold)
    Text("Keep it in airplane mode. Requests come from Lute, and signatures go back, as QR codes on the screens; the keys never leave this phone.")
    Text("Your device passphrase", fontWeight = FontWeight.Bold)
    Text("Your keys are encrypted with a device passphrase you choose next and type every time you open the app. It protects them if the phone is lost or stolen.")
    Text("Your recovery phrases", fontWeight = FontWeight.Bold)
    Text(
        "The passphrase is NOT a backup. Each account has a recovery phrase of 24 or 25 words, which you will write on paper. " +
            "Those words are how you get an account back if this phone is lost or broken.",
        color = CautionAmber,
    )
}

/** Typing a passphrase on the in-app keyboard. */
@Composable
private fun PassphrasePage(
    app: App,
    title: String,
    intro: String?,
    label: String,
    error: String?,
    onBack: (() -> Unit)?,
    doneLabel: String = "Next",
    /** What was typed is cleared whenever this changes. */
    resetKey: Any? = null,
    /** Shown under the entry. */
    extra: @Composable () -> Unit = {},
    /** Shown above the intro. */
    header: @Composable () -> Unit = {},
    /** Icon buttons at the right of the title. */
    titleActions: @Composable RowScope.() -> Unit = {},
    onSubmit: (String) -> Unit,
) {
    // A lock clears it too: see App.locks.
    var value by remember(title, label, resetKey, app.locks) { mutableStateOf("") }
    KeyboardPage(
        title, onBack,
        keyboard = {
            InAppKeyboard(
                onChar = { if (value.length < 256) value += it },
                onBackspace = { value = value.dropLast(1) },
                onDone = { onSubmit(value) },
                onTiming = { app.backend.addTiming(it) },
                doneLabel = doneLabel,
            )
        },
        titleActions = titleActions,
    ) {
        header()
        intro?.let { Text(it) }
        // Keyed, so that after a lock the field is masked again.
        key(title, label, app.locks) { EntryField(label, value, masked = true) }
        error?.let { Text(it, color = WarningRed) }
        extra()
    }
}

@Composable
private fun NewPassphrase(app: App) {
    // The first entry is forgotten on a lock, with what is being typed.
    var first by remember(app.locks) { mutableStateOf<String?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    if (first == null) {
        PassphrasePage(
            app, "Choose a passphrase",
            "Several unrelated words make a good passphrase: long, and easy to type. It is not a recovery phrase: choose something new. If you forget it, " +
                "the keys on this phone can only be recovered from their recovery phrases.",
            "Device passphrase", error, onBack = { app.go(Screen.Welcome) },
        ) {
            val problem = app.backend.passphraseProblem(it)
            if (problem.isEmpty()) {
                first = it
                error = null
            } else {
                error = problem
            }
        }
    } else {
        PassphrasePage(app, "Choose a passphrase", null, "Type it again", error, onBack = { first = null }, doneLabel = "Create") {
            if (it == first) app.setup(it) else {
                first = null
                error = "The two did not match. Try again."
            }
        }
    }
}

@Composable
private fun Unlock(app: App, note: String?) {
    PassphrasePage(
        app, "Unlock", null, "Device passphrase", note,
        onBack = null, doneLabel = "Unlock", resetKey = app.rejections,
        header = { LuteBanner(app.backend.version()) },
        extra = { NetworkButton(app) },
        // The way out of a lockdown that keeps the keys locked, kept out
        // of the way behind help.
        titleActions = {
            if (app.device.owner) {
                IconButton(onClick = { app.go(Screen.LockHelp) }, modifier = Modifier.testTag("lockHelp")) {
                    Icon(AppIcons.Help, contentDescription = "Why this phone is locked down")
                }
            }
        },
    ) {
        app.unlock(it)
    }
}

/** What the lockdown does and why, and how to lift it. */
@Composable
private fun LockHelp(app: App) = Page("This phone is locked down", { app.go(Screen.Unlock()) }) {
    Text("Lute Airgap controls this phone so that it stays a dedicated, offline signing device, and nothing else on it can reach your keys.")
    Text("While it is locked down", fontWeight = FontWeight.Bold)
    Text("Only Lute Airgap runs. Networks and Bluetooth cannot be set up, no other app can be installed, USB sticks are read only for an update, USB debugging is off, and screenshots are blocked.")
    Text("Android's lock screen is replaced by this one. Your keys are encrypted with your device passphrase, and lock again after a few minutes without a touch, when the screen goes off, or when the phone goes online.")
    Text("Keys stay locked while the phone is online", fontWeight = FontWeight.Bold)
    Text("Turn on airplane mode, and turn off Wi-Fi and mobile data. This screen offers a button for it when one is on.")
    Text("Releasing the phone", fontWeight = FontWeight.Bold)
    Text("Releasing lifts the lockdown: other apps, settings, Wi-Fi and adb work again, and Lute Airgap can be uninstalled. Your keys stay. To lock the phone down again it must be reset and set up from the start.")
    Text("It is here so that the phone can be released even if the keys cannot be unlocked. It takes your device passphrase.")
    Spacer(Modifier.height(8.dp))
    OutlinedButton(onClick = { app.go(Screen.Release) }, modifier = Modifier.fillMaxWidth()) {
        Text("Release this phone", color = WarningRed)
    }
    Spacer(Modifier.height(16.dp))
}

// ----- home ----------------------------------------------------------------

/**
 * Accounts: one card each, with its whole address. Sending them to Lute and
 * locking are in the bar above; signing is in the middle of the tabs below.
 */
@Composable
private fun Home(app: App) {
    val brand = LocalBrand.current
    val any = app.accounts.isNotEmpty()
    TabScreen(app, Tab.Accounts) {
        Row(Modifier.fillMaxWidth().padding(start = 20.dp, end = 8.dp, top = 8.dp, bottom = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            Text("Accounts", Modifier.weight(1f), fontSize = 28.sp, fontWeight = FontWeight.Bold)
            IconButton(onClick = { app.lock() }, modifier = Modifier.testTag("lock")) {
                Icon(AppIcons.Lock, contentDescription = "Lock")
            }
        }
        Column(
            Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            if (!any) {
                Text("No accounts yet. Create one, or restore one from its recovery phrase.", color = brand.muted)
            }
            app.accounts.forEach { a -> AccountCard(a) { app.go(Screen.AccountDetail(a)) } }
            if (any) {
                // How Lute learns of the accounts: shown where they are.
                Button(
                    onClick = { app.go(Screen.Export) },
                    modifier = Modifier.fillMaxWidth().height(52.dp).testTag("export"),
                    colors = ButtonDefaults.buttonColors(containerColor = brand.accentSoft, contentColor = brand.accent),
                ) {
                    Icon(AppIcons.QrCode, contentDescription = null, modifier = Modifier.size(20.dp))
                    Spacer(Modifier.width(10.dp))
                    Text("Send accounts to Lute", fontWeight = FontWeight.SemiBold)
                }
            }
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                OutlinedButton(onClick = { app.go(Screen.ChooseType(false)) }, modifier = Modifier.weight(1f).height(48.dp)) { Text("New account") }
                OutlinedButton(onClick = { app.go(Screen.ChooseType(true)) }, modifier = Modifier.weight(1f).height(48.dp)) { Text("Restore") }
            }
            // Room for the Sign button, which rises above the tabs.
            Spacer(Modifier.height(16.dp))
        }
    }
}

@Composable
private fun AccountCard(a: Account, onClick: () -> Unit) {
    val brand = LocalBrand.current
    val pq = a.type == "falcon25"
    val badge = when {
        pq -> "Falcon25"
        a.hd -> "HD"
        else -> "Algo25"
    }
    Column(
        Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(18.dp))
            .background(MaterialTheme.colorScheme.surfaceContainerLow)
            .border(1.dp, brand.border, RoundedCornerShape(18.dp))
            .clickable(onClick = onClick)
            .padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(a.name, Modifier.weight(1f), fontSize = 17.sp, fontWeight = FontWeight.SemiBold)
            Text(
                badge,
                Modifier
                    .clip(RoundedCornerShape(50))
                    .background(if (pq) brand.accentSoft else MaterialTheme.colorScheme.surfaceVariant)
                    .padding(horizontal = 10.dp, vertical = 4.dp),
                style = MaterialTheme.typography.labelSmall,
                fontWeight = FontWeight.SemiBold,
                color = if (pq) brand.accent else MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        // The whole address, never shortened or split up.
        Text(a.addr, fontFamily = Mono, style = MaterialTheme.typography.bodySmall.copy(lineHeight = 18.sp), color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

private enum class Tab { Accounts, Device }

/** A screen with the tabs below it: Accounts, Sign in the middle, Device. */
private val TabBarHeight = 84.dp
/** How far the Sign button rises above the bar. */
private val SignRise = 22.dp

@Composable
private fun TabScreen(app: App, current: Tab, content: @Composable ColumnScope.() -> Unit) {
    Box(Modifier.fillMaxSize()) {
        Column(Modifier.fillMaxSize().padding(bottom = TabBarHeight), content = content)
        TabBar(app, current, Modifier.align(Alignment.BottomCenter))
    }
}

/**
 * The tabs, laid over the bottom of the screen so the Sign button can rise
 * above them and still be tapped all over: the strip beside it is empty,
 * and passes touches through to the screen.
 */
@Composable
private fun TabBar(app: App, current: Tab, modifier: Modifier) {
    val brand = LocalBrand.current
    val colors = MaterialTheme.colorScheme
    val canSign = app.accounts.isNotEmpty()
    Box(modifier.fillMaxWidth().height(TabBarHeight + SignRise)) {
        Column(Modifier.align(Alignment.BottomCenter).fillMaxWidth().height(TabBarHeight)) {
            HorizontalDivider(color = brand.border)
            Row(
                Modifier.fillMaxSize().background(colors.surfaceContainerLow).padding(horizontal = 8.dp),
                verticalAlignment = Alignment.Bottom,
            ) {
                TabItem(AppIcons.Key, "Accounts", current == Tab.Accounts, Modifier.weight(1f)) { app.go(Screen.Home) }
                Spacer(Modifier.weight(1f))
                TabItem(AppIcons.Shield, "Device", current == Tab.Device, Modifier.weight(1f)) { app.go(Screen.Status) }
            }
        }
        // Signing, the app's main action, in the middle and raised.
        Column(
            Modifier
                .align(Alignment.TopCenter)
                .clip(RoundedCornerShape(16.dp))
                .selectable(selected = false, enabled = canSign, role = Role.Button) { app.go(Screen.Scan) }
                .padding(horizontal = 12.dp)
                .testTag("sign"),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Box(
                Modifier
                    .size(64.dp)
                    .clip(RoundedCornerShape(22.dp))
                    .background(if (canSign) brand.fill else colors.surfaceVariant),
                contentAlignment = Alignment.Center,
            ) {
                Icon(AppIcons.Scan, contentDescription = null, tint = if (canSign) brand.onFill else brand.muted, modifier = Modifier.size(30.dp))
            }
            Text(
                "Sign",
                style = MaterialTheme.typography.labelMedium,
                fontWeight = FontWeight.SemiBold,
                color = if (canSign) colors.onSurface else brand.muted,
            )
        }
    }
}

@Composable
private fun TabItem(icon: ImageVector, label: String, selected: Boolean, modifier: Modifier, onClick: () -> Unit) {
    val brand = LocalBrand.current
    val color = if (selected) brand.accent else brand.muted
    Column(
        modifier
            .selectable(selected = selected, role = Role.Tab, onClick = onClick)
            .padding(bottom = 12.dp, top = 8.dp)
            .testTag("tab-$label"),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Box(
            Modifier
                .clip(RoundedCornerShape(50))
                .background(if (selected) brand.accentSoft else Color.Transparent)
                .padding(horizontal = 18.dp, vertical = 4.dp),
        ) {
            Icon(icon, contentDescription = null, tint = color, modifier = Modifier.size(22.dp))
        }
        Text(label, style = MaterialTheme.typography.labelMedium, fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium, color = color)
    }
}

/**
 * Lute's triskelion and wordmark, with "AIRGAP" and the version: as the
 * stick's lock screen has.
 */
@Composable
private fun LuteBanner(version: String, modifier: Modifier = Modifier) {
    val brand = LocalBrand.current
    Row(
        modifier.fillMaxWidth().padding(vertical = 12.dp),
        horizontalArrangement = Arrangement.Center,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Image(painterResource(R.drawable.lute_mark), contentDescription = null, modifier = Modifier.height(72.dp))
        Spacer(Modifier.width(18.dp))
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Image(
                painterResource(R.drawable.lute_wordmark),
                contentDescription = "Lute",
                modifier = Modifier.height(34.dp),
                colorFilter = ColorFilter.tint(MaterialTheme.colorScheme.onSurface),
            )
            Text(
                "AIRGAP  $version",
                style = MaterialTheme.typography.labelMedium,
                letterSpacing = 3.sp,
                color = brand.muted,
            )
        }
    }
}

// ----- new and restored accounts ---------------------------------------------

@Composable
private fun ChooseType(app: App, restoring: Boolean) = Page(if (restoring) "Restore an account" else "New account", { app.go(Screen.Home) }) {
    if (restoring) {
        // Lute Airgap is where phrases are made, not where they are kept
        // safe after the fact: a phrase that was ever online stays exposed.
        Text(
            "Restore only a phrase that Lute Airgap made, on this phone or another device. A phrase from an online wallet is not made safe by moving it here, as it has been online already: create a new account here and move the funds, or rekey, to it instead. Ledger recovery phrases are not supported.",
            color = CautionAmber,
        )
        Text("Which kind of account does the phrase belong to? HD phrases have 24 words. The same 25 words give a different address as Falcon25 and as Algo25, so pick the one you used when the account was created.")
    } else {
        Text("What kind of key should protect this account?")
    }
    listOf(
        Triple("falcon25", "Falcon25", "A Falcon-1024 key, designed to stay secure against quantum computers. Transactions cost a little more in fees because the signatures are larger. 25 words."),
        Triple("algo25", "Algo25", "The standard Algorand account, an Ed25519 key. Smallest fees, but not quantum-resistant. 25 words."),
        Triple("xhd", "HD", "Like Algo25, but one phrase holds many accounts. Not quantum-resistant. 24 words."),
    ).forEach { (type, label, hint) ->
        Card(Modifier.fillMaxWidth().clickable { if (restoring) app.go(Screen.RestoreWords(type)) else app.newKey(type) }) {
            Column(Modifier.padding(12.dp)) {
                Text(label, fontWeight = FontWeight.Medium)
                Text(hint, style = MaterialTheme.typography.bodySmall)
            }
        }
    }
}

/**
 * Words in numbered columns. With [onTap], each word can be tapped (to
 * retype it); [editing] marks the one being retyped.
 */
@Composable
private fun WordGrid(words: List<String>, count: Int, editing: Int? = null, onTap: ((Int) -> Unit)? = null) {
    val rows = (count + 2) / 3
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        for (r in 0 until rows) {
            Row(Modifier.fillMaxWidth()) {
                for (c in 0 until 3) {
                    val i = c * rows + r
                    if (i < count) {
                        val tappable = onTap != null && i < words.size
                        Text(
                            "${(i + 1).toString().padStart(2)} ${if (i == editing) "______" else words.getOrElse(i) { "______" }}",
                            fontFamily = Mono,
                            color = if (i == editing) MaterialTheme.colorScheme.primary else Color.Unspecified,
                            modifier = Modifier.weight(1f).then(
                                if (tappable) Modifier.clickable { onTap!!(i) }.testTag("word-$i") else Modifier,
                            ),
                        )
                    } else {
                        Spacer(Modifier.weight(1f))
                    }
                }
            }
        }
    }
}

@Composable
private fun ShowWords(app: App, key: NewKey) = Page("Recovery phrase", action = PageAction("I have written them down") { app.go(Screen.Quiz(key)) }) {
    Text(
        "Write these ${key.words.size} words on paper, in order, with their numbers. Anyone who has them controls the account; if you lose them and this phone, the account is gone.",
        color = CautionAmber,
    )
    Text("Do not photograph them or type them into an online device.")
    WordGrid(key.words, key.words.size)
    Text("Account type: ${key.typeLabel}. Note this next to the words.")
    Text(key.addr, fontFamily = Mono, style = MaterialTheme.typography.bodySmall)
    TextButton(onClick = { app.discardNewKey() }) { Text("Cancel and throw this key away") }
}

/**
 * Collects words on the in-app keyboard, one per label, with suggestions
 * from the core's word list. Backspace only edits the word being typed; to
 * fix an earlier word, tap it in the grid and type it again.
 */
@Composable
private fun WordsEntry(
    app: App,
    title: String,
    intro: String,
    labels: List<String>,
    onBack: () -> Unit,
    showGrid: Boolean,
    onDone: (List<String>) -> Unit,
) {
    val words = remember(title) { mutableStateListOf<String>() }
    var typed by remember(title) { mutableStateOf("") }
    // The earlier word being retyped, if one was tapped.
    var editing by remember(title) { mutableStateOf<Int?>(null) }
    val current = editing ?: words.size
    val suggestions = if (typed.isEmpty()) emptyList() else app.backend.suggest(typed, 6)
    fun accept(w: String) {
        val e = editing
        if (e != null) words[e] = w else if (words.size < labels.size) words.add(w)
        editing = null
        typed = ""
    }
    KeyboardPage(
        title, onBack,
        keyboard = {
            InAppKeyboard(
                onChar = { c ->
                    when {
                        c == ' ' -> app.backend.complete(typed).takeIf { it.isNotEmpty() }?.let(::accept)
                        current < labels.size && typed.length < 12 -> typed += c
                    }
                },
                onBackspace = { if (typed.isNotEmpty()) typed = typed.dropLast(1) },
                onDone = {
                    if (editing == null && words.size == labels.size) onDone(words.toList())
                    else app.backend.complete(typed).takeIf { it.isNotEmpty() }?.let(::accept)
                },
                onTiming = { app.backend.addTiming(it) },
                lettersOnly = true,
                doneLabel = if (editing == null && words.size == labels.size) "Continue" else "Next",
            )
        },
    ) {
        Text(intro)
        val retype = { i: Int ->
            editing = i
            typed = ""
        }
        if (showGrid) {
            WordGrid(words, labels.size, editing, onTap = retype)
        } else {
            labels.forEachIndexed { i, l ->
                Text(
                    "$l: ${if (i == editing) "" else words.getOrElse(i) { "" }}",
                    fontFamily = Mono,
                    modifier = if (i < words.size) Modifier.clickable { retype(i) }.testTag("word-$i") else Modifier,
                )
            }
        }
        if (current < labels.size) {
            EntryField(labels[current], typed, masked = false)
            WordInput(typed, suggestions, onPick = ::accept)
            if (editing != null) {
                TextButton(onClick = { editing = null; typed = "" }) { Text("Keep \"${words[current]}\"") }
            } else if (words.isNotEmpty()) {
                Text("To fix a word, tap it.", style = MaterialTheme.typography.bodySmall)
            }
        } else {
            Text("All words entered. To fix a word, tap it.", color = MaterialTheme.colorScheme.primary)
        }
    }
}

@Composable
private fun Quiz(app: App, key: NewKey) = WordsEntry(
    app, "Check your copy",
    "To make sure the phrase on your paper is right, type the words asked for.",
    key.quiz.map { "Word $it" },
    onBack = { app.go(Screen.ShowWords(key)) },
    showGrid = false,
) { app.checkQuiz(key, it) }

@Composable
private fun RestoreWords(app: App, type: String) = app.backend.phraseWords(type).let { count ->
    WordsEntry(
        app, "Recovery phrase",
        "Type the $count words in order. A few letters are usually enough for each.",
        (1..count).map { "Word $it" },
        onBack = { app.go(Screen.ChooseType(true)) },
        showGrid = true,
    ) { app.restorePreview(type, it) }
}

@Composable
private fun RestoreConfirm(app: App, type: String, words: List<String>, preview: Account) {
    var naming by remember { mutableStateOf(false) }
    if (naming) {
        NameEntry(app, "Name the account", "") { app.restore(type, words, it) }
        return
    }
    Page("Save this account?", { app.go(Screen.RestoreWords(type)) }, PageAction("Save it") { naming = true }) {
        Text("Type: ${preview.typeLabel}")
        Text(preview.addr, fontFamily = Mono)
        Text("If this is not the address you expected, the phrase belongs to the other kind of account. Go back and restore it as that kind.")
    }
}

/**
 * An HD phrase just typed: which of its accounts to save, starting at its
 * first. Leaving asks first, since the words would have to be typed again.
 */
@Composable
private fun RestorePath(app: App, words: List<String>) {
    var leaving by remember { mutableStateOf(false) }
    BackHandler { leaving = true }
    AccountPicker(
        app, "Restore an account",
        "Choose the account of this phrase to save. Account 0 is its first. Once one is saved, add the others from it without typing the words again.",
        start = 0,
        note = null,
        onBack = { leaving = true },
        address = { account -> app.restoreAddress(words, account) },
    ) { account, name -> app.restore("xhd", words, name, account) }
    if (leaving) {
        AlertDialog(
            onDismissRequest = { leaving = false },
            title = { Text("Leave without saving?") },
            text = { Text("The words you typed will have to be typed again.") },
            dismissButton = { TextButton(onClick = { leaving = false }) { Text("Stay") } },
            confirmButton = { TextButton(onClick = { app.go(Screen.RestoreWords("xhd")) }) { Text("Leave") } },
        )
    }
}

/** A short name, typed on the in-app keyboard; empty takes the default. */
@Composable
private fun NameEntry(app: App, title: String, initial: String, onDone: (String) -> Unit) {
    var value by remember(title) { mutableStateOf(initial) }
    KeyboardPage(
        title, onBack = null,
        keyboard = {
            InAppKeyboard(
                onChar = { if (value.length < 40) value += it },
                onBackspace = { value = value.dropLast(1) },
                onDone = { onDone(value.trim()) },
                onTiming = { app.backend.addTiming(it) },
                doneLabel = "Save",
            )
        },
    ) {
        Text("A name helps you tell accounts apart here and in Lute. Leave it empty for a default.")
        EntryField("Name", value, masked = false)
    }
}

@Composable
private fun AccountDetail(app: App, account: Account) = Page(account.name, { app.go(Screen.Home) }) {
    Text(account.typeLabel)
    if (account.path.isNotEmpty()) Text("Path: ${account.path}", fontFamily = Mono)
    Text("Address", style = MaterialTheme.typography.labelMedium)
    Text(account.addr, fontFamily = Mono)
    OutlinedButton(onClick = { app.go(Screen.Rename(account)) }, modifier = Modifier.fillMaxWidth()) { Text("Rename") }
    OutlinedButton(onClick = { app.go(Screen.PhrasePassphrase(account)) }, modifier = Modifier.fillMaxWidth()) {
        Text("Show recovery phrase")
    }
    if (account.hd) {
        OutlinedButton(onClick = { app.startDerive(account) }, modifier = Modifier.fillMaxWidth().testTag("derive")) {
            Text("Add an account from this phrase")
        }
    }
    OutlinedButton(onClick = { app.go(Screen.Delete(account)) }, modifier = Modifier.fillMaxWidth()) {
        Text("Remove from this phone", color = WarningRed)
    }
}

@Composable
private fun PhrasePassphrase(app: App, account: Account) {
    PassphrasePage(
        app, "Show recovery phrase",
        "Anyone who sees these words controls \"${account.name}\". Make sure no one is watching, then type your passphrase.",
        "Device passphrase", null, onBack = { app.go(Screen.AccountDetail(account)) }, doneLabel = "Show",
        resetKey = app.rejections,
    ) { app.showPhrase(account, it) }
}

@Composable
private fun ShownPhrase(app: App, account: Account, words: List<String>) =
    Page("Recovery phrase", action = PageAction("Done") { app.go(Screen.AccountDetail(account)) }) {
        Text("\"${account.name}\", ${account.typeLabel}.", style = MaterialTheme.typography.titleMedium)
        Text(
            "Write these ${words.size} words on paper, in order, with their numbers, and the account type. Do not photograph them or type them into an online device.",
            color = CautionAmber,
        )
        WordGrid(words, words.size)
    }

@Composable
private fun DeleteAccount(app: App, account: Account) {
    val note = remember(account.addr) { runCatching { app.backend.removeNote(account.addr) }.getOrDefault("") }
    PassphrasePage(
        app, "Remove \"${account.name}\"?",
        "This deletes the key from this phone. Without its ${app.backend.phraseWords(account.type)}-word recovery phrase, the account and its funds are gone for good." +
            (if (note.isEmpty()) "" else "\n\n$note") + "\n\nType your passphrase to remove it.",
        "Device passphrase", null, onBack = { app.go(Screen.AccountDetail(account)) }, doneLabel = "Remove",
        resetKey = app.rejections,
    ) { app.delete(account, it) }
}

/** Another account of [Screen.DeriveNumbers.parent]'s phrase, to add. */
@Composable
private fun DeriveNumbers(app: App, s: Screen.DeriveNumbers) = AccountPicker(
    app, "Add an account",
    "Another account of the phrase of \"${s.parent.name}\". It needs no new words: that phrase restores it too.",
    start = s.next,
    note = "Account ${s.next} is the next one not on this phone.",
    onBack = { app.go(Screen.AccountDetail(s.parent)) },
    address = { account -> app.deriveAddress(s.parent, account) },
) { account, name -> app.addDerived(s.parent, account, name) }

/**
 * Chooses an account of an HD phrase by its number, from [start], moved
 * one at a time, with its path and address shown as it changes. Continue
 * names the account, then [onSave] saves it; an account already on this
 * phone cannot be chosen.
 */
@Composable
private fun AccountPicker(
    app: App,
    title: String,
    intro: String,
    start: Int,
    note: String?,
    onBack: () -> Unit,
    address: suspend (account: Int) -> Account?,
    onSave: (account: Int, name: String) -> Unit,
) {
    var account by remember { mutableStateOf(start) }
    var naming by remember { mutableStateOf(false) }
    // The address index is always 0: accounts are told apart by their
    // number alone, so there is no second number to explain.
    val path = "m/44'/283'/$account'/0/0"
    val derived by produceState<Account?>(null, account) { value = address(account) }
    // Until the new one arrives, the last address belongs to another path:
    // show none rather than that.
    val shown = derived?.takeIf { it.path == path }
    val held = shown != null && shown.name.isNotEmpty()
    if (naming) {
        BackHandler { naming = false }
        NameEntry(app, "Name the account", "") { onSave(account, it) }
        return
    }
    Page(title, onBack, PageAction("Continue", enabled = shown != null && !held) { naming = true }) {
        Text(intro)
        AccountStepper(account) { account = it }
        Text("Path: $path", fontFamily = Mono, modifier = Modifier.testTag("derive-path"))
        Text("Address", style = MaterialTheme.typography.labelMedium)
        Text(shown?.addr ?: "", fontFamily = Mono, minLines = 2, modifier = Modifier.testTag("derive-address"))
        if (held) Text("Already on this phone, named \"${shown!!.name}\".", color = CautionAmber)
        note?.let { Text(it, style = MaterialTheme.typography.bodySmall) }
    }
}

/**
 * An HD account number between chevrons that move it one at a time: it
 * stays from 0 to 2^31 - 1.
 */
@Composable
private fun AccountStepper(value: Int, onChange: (Int) -> Unit) {
    val tag = "derive-account"
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        OutlinedButton(
            onClick = { onChange(value - 1) },
            enabled = value > 0,
            modifier = Modifier.width(64.dp).height(48.dp).testTag("$tag-down"),
        ) { Icon(AppIcons.ChevronLeft, contentDescription = "Previous account") }
        Text(
            "Account $value",
            Modifier.weight(1f),
            style = MaterialTheme.typography.titleMedium,
            textAlign = TextAlign.Center,
        )
        OutlinedButton(
            onClick = { onChange(value + 1) },
            enabled = value < Int.MAX_VALUE,
            modifier = Modifier.width(64.dp).height(48.dp).testTag("$tag-up"),
        ) { Icon(AppIcons.ChevronRight, contentDescription = "Next account") }
    }
}

// ----- QR ------------------------------------------------------------------------

@Composable
private fun Export(app: App) {
    var payload by remember { mutableStateOf<ByteArray?>(null) }
    LaunchedEffect(Unit) { app.run("Preparing", { app.backend.exportAccounts() }) { payload = it } }
    Page("Send accounts to Lute", { app.go(Screen.Home) }) {
        Text("In Lute, choose Add account, then Airgap account, then Scan from phone, and hold this screen up to the camera.")
        Text("The codes hold public addresses only: nothing in them can spend your funds.", style = MaterialTheme.typography.bodySmall)
        payload?.let { bytes -> QrLoop(remember(bytes) { app.backend.qrSource(bytes) }) }
    }
}

@Composable
private fun Scan(app: App) = Page("Scan the request", { app.go(Screen.Home) }) {
    Text("In Lute, choose Phone on the signing screen, and point this camera at the code it shows.")
    QrScanner(remember { app.backend.qrSink() }) { app.reviewScanned(it) }
}

@Composable
private fun Signed(app: App, bytes: ByteArray, count: Int, signIn: Boolean) = Page("Signed", action = PageAction("Done") { app.go(Screen.Home) }) {
    Text(
        (if (signIn) "Sign-in signed." else "$count ${if (count == 1) "transaction" else "transactions"} signed.") +
            " In Lute, click Next until the step Scan the signed code, and hold this screen up to its camera.",
        color = MaterialTheme.colorScheme.primary,
    )
    QrLoop(remember(bytes) { app.backend.qrSource(bytes) })
}

// ----- settings, status -----------------------------------------------------

@Composable
private fun SettingsScreen(app: App) {
    val settingsChoice = remember { mutableStateOf<Long?>(null) }
    Page("Settings", { app.go(Screen.Status) }) {
        Text("Lock after", style = MaterialTheme.typography.titleMedium)
        Text("The keys lock after this long without a touch, and always when the app is left or the screen is turned off. The screen stays on until then.", style = MaterialTheme.typography.bodySmall)
        val current = settingsChoice.value ?: app.autoLockSeconds()
        AUTO_LOCKS.forEach { (seconds, label) ->
            Row(
                Modifier.fillMaxWidth().clickable { app.setAutoLock(seconds); settingsChoice.value = seconds },
                verticalAlignment = Alignment.CenterVertically,
            ) {
                RadioButton(selected = current == seconds, onClick = { app.setAutoLock(seconds); settingsChoice.value = seconds })
                Text(label)
            }
        }
        HorizontalDivider()
        Text("Theme", style = MaterialTheme.typography.titleMedium)
        THEMES.forEach { (value, label) ->
            Row(
                Modifier.fillMaxWidth().clickable { app.chooseTheme(value) },
                verticalAlignment = Alignment.CenterVertically,
            ) {
                RadioButton(selected = app.theme == value, onClick = { app.chooseTheme(value) })
                Text(label)
            }
        }
        HorizontalDivider()
        OutlinedButton(onClick = { app.go(Screen.ChangePassphrase) }, modifier = Modifier.fillMaxWidth()) { Text("Change passphrase") }
    }
}

@Composable
private fun ChangePassphrase(app: App) {
    // A refused current passphrase starts the change over, cleared.
    var step by remember(app.rejections) { mutableStateOf(0) }
    var current by remember(app.rejections) { mutableStateOf("") }
    var next by remember(app.rejections) { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }
    when (step) {
        0 -> PassphrasePage(app, "Change passphrase", "Type your current passphrase.", "Current passphrase", error, { app.go(Screen.Settings) }) {
            current = it
            error = null
            step = 1
        }
        1 -> PassphrasePage(app, "Change passphrase", "Type the new passphrase.", "New passphrase", error, { step = 0 }) {
            val problem = app.backend.passphraseProblem(it)
            if (problem.isEmpty()) {
                next = it
                error = null
                step = 2
            } else {
                error = problem
            }
        }
        else -> PassphrasePage(app, "Change passphrase", null, "Type it again", error, { step = 1 }, doneLabel = "Change") {
            if (it == next) app.changePassphrase(current, next) else {
                error = "The two did not match. Try again."
                step = 1
            }
        }
    }
}

@Composable
private fun Status(app: App) {
    var policy by remember { mutableStateOf<Policy?>(null) }
    LaunchedEffect(Unit) { app.policy { policy = it } }
    val context = LocalContext.current
    val fingerprint = remember { certFingerprint(context) }
    TabScreen(app, Tab.Device) { Page("Device", titleActions = {
        IconButton(onClick = { app.go(Screen.Settings) }, modifier = Modifier.testTag("settings")) {
            Icon(AppIcons.Settings, contentDescription = "Settings")
        }
    }) {
        policy?.let { p ->
            Text(
                if (!p.ok) "KEYS LOCKED: this phone fails the airgap check" else if (p.lockedDown) "Locked down" else "Not locked down",
                style = MaterialTheme.typography.titleMedium,
                color = if (!p.ok) WarningRed else if (p.lockedDown) MaterialTheme.colorScheme.primary else CautionAmber,
            )
            p.findings.forEach { f ->
                Text(
                    when (f.level) {
                        Level.Block -> "✗ "
                        Level.Warn -> "! "
                        Level.Ok -> "✓ "
                    } + f.text,
                    color = when (f.level) {
                        Level.Block -> WarningRed
                        Level.Warn -> CautionAmber
                        Level.Ok -> MaterialTheme.colorScheme.onSurface
                    },
                )
            }
        }
        OutlinedButton(onClick = { app.go(Screen.Update) }, modifier = Modifier.fillMaxWidth()) {
            Text("Update from a USB stick")
        }
        if (app.device.owner) {
            OutlinedButton(onClick = { app.go(Screen.Release) }, modifier = Modifier.fillMaxWidth()) {
                Text("Release this phone")
            }
        }
        HorizontalDivider()
        Text("Version ${app.backend.version()}")
        Text(app.backend.keyProtection())
        Text("Release keys: ${app.backend.releaseKeys().ifEmpty { "none built in" }}", fontFamily = Mono, style = MaterialTheme.typography.bodySmall)
        Text("App signing certificate (SHA-256):", style = MaterialTheme.typography.labelMedium)
        Text(fingerprint, fontFamily = Mono, style = MaterialTheme.typography.bodySmall)
        Spacer(Modifier.height(8.dp))
        Text(
            "Compare the certificate with the one published in the Lute Airgap docs. A different one means this is not the official app.",
            style = MaterialTheme.typography.bodySmall,
        )
        Spacer(Modifier.height(16.dp))
    } }
}

@Composable
private fun UpdateScreen(app: App) {
    val context = LocalContext.current
    val pick = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri == null) app.noUpdateChosen() else app.checkUpdate { readUpdate(context, uri) }
    }
    val choose = PageAction("Choose the update file") {
        val types = arrayOf("application/x-tar", "application/octet-stream", "*/*")
        app.device.beginReadingStick(
            Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*"),
        )
        pick.launch(types)
    }
    Page("Update", { app.backToStatus() }, choose) {
        Text("Download lute-airgap-android-update-<version>.tar from the Lute Airgap releases on a computer, and copy it to a USB stick.")
        Text("Tap Choose the update file, then plug the stick into this phone, and choose the file on it. A stick plugged in before may not show.")
        Text("Only an update signed with a Lute Airgap release key, and newer than this version (${app.backend.version()}), is accepted.")
    }
}

@Composable
private fun UpdateReady(app: App, update: UpdateInfo) = Page("Install the update?", { app.backToStatus() }, PageAction("Install") { app.installUpdate(update) }) {
    Text("Version ${update.version}, signed with release key ${update.keyId}.", style = MaterialTheme.typography.titleMedium)
    Text("It replaces version ${app.backend.version()}. Your keys and settings stay.")
    Text("Check the key against the one published in the Lute Airgap docs.", style = MaterialTheme.typography.bodySmall)
}

/** No Back and no action: there is nothing to do but wait. */
@Composable
private fun Installing(app: App, version: String) = Page("Installing the update") {
    Row(verticalAlignment = Alignment.CenterVertically) {
        CircularProgressIndicator()
        Spacer(Modifier.width(16.dp))
        Text("Installing version $version…", style = MaterialTheme.typography.titleMedium)
    }
    if (app.device.owner) {
        Text("This takes up to a minute. Lute Airgap closes, then opens again, locked, in the new version. Your keys stay.")
    } else {
        Text("Confirm the install when Android asks. Lute Airgap closes, then opens again, locked, in the new version. Your keys stay.")
    }
    Text("Leave the phone as it is until then.")
}

@Composable
private fun ReleasePhone(app: App) {
    PassphrasePage(
        app, "Release this phone?",
        "This lifts the lockdown: other apps, settings, Wi-Fi and adb work again, and Lute Airgap gives up control of the phone and can be uninstalled. Your keys stay. To set the phone up as a dedicated device again, it must be reset. Type your passphrase to release it.",
        "Device passphrase", null, onBack = { app.backToStatus() }, doneLabel = "Release",
        resetKey = app.rejections,
    ) { app.releasePhone(it) }
}

private fun certFingerprint(context: Context): String = runCatching {
    val pm = context.packageManager
    val cert = if (Build.VERSION.SDK_INT >= 28) {
        pm.getPackageInfo(context.packageName, PackageManager.GET_SIGNING_CERTIFICATES).signingInfo!!.apkContentsSigners[0]
    } else {
        @Suppress("DEPRECATION")
        pm.getPackageInfo(context.packageName, PackageManager.GET_SIGNATURES).signatures!![0]
    }
    MessageDigest.getInstance("SHA-256").digest(cert.toByteArray()).joinToString(":") { "%02X".format(it) }
}.getOrDefault("unknown")
