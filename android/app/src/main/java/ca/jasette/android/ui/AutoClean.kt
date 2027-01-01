package ca.jasette.android.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.*
import kotlinx.coroutines.delay

private fun lang(fr: String, en: String) = if (Langue.anglais) en else fr

@Composable
internal fun AutoCleanFlag(m: Msg, dismiss: () -> Unit) {
    val state = AutoClean.states[m.conv] ?: return
    if (!state.flagAvailable || m.local || m.id.isBlank()) return
    val flagged = m.id in state.flags
    Box(
        Modifier.size(40.dp).clip(formeRonde).background(if (flagged) P.choisi else P.menu)
            .clickable(enabled = m.conv !in AutoClean.pending, role = Role.Button) {
                AutoClean.toggle(m)
                dismiss()
            },
        contentAlignment = Alignment.Center,
    ) {
        Icon(Icones.flag, if (flagged) lang("Retirer le drapeau", "Unflag message") else lang("Ajouter un drapeau", "Flag message"),
            tint = if (flagged) P.accent else P.texteFort, modifier = Modifier.size(21.dp))
    }
}

@Composable
internal fun AutoCleanBanner(id: String, open: () -> Unit) {
    val state = AutoClean.states[id] ?: return
    val error = AutoClean.errors[id] ?: state.error
    if (!state.supported || (state.minutes == 0 && state.last == 0L && error.isEmpty())) return
    val now by produceState(System.currentTimeMillis(), id, state.next) {
        while (true) {
            value = System.currentTimeMillis()
            delay(10_000)
        }
    }
    val minutes = ((state.next - now).coerceAtLeast(0) + 59_999) / 60_000
    val soon = state.minutes > 0 && state.next > 0 && minutes in 1..60
    val details = buildList {
        if (state.last > 0) add(lang("Dernier nettoyage le ", "Last cleanup ") + autoCleanDate(state.last))
        when {
            error.isNotEmpty() -> add(autoCleanError(error))
            state.busy -> add(autoCleanError("busy"))
            state.minutes > 0 && state.next > 0 -> when {
                minutes == 0L -> add(lang("Échéance atteinte, en attente du serveur.", "Cleanup due, waiting for the server."))
                soon -> add(lang("Attention, nettoyage dans ", "Cleanup in ") + autoCleanInterval(minutes.toInt()) +
                    if (state.keepFlagged) lang(". Marque tes messages importants avec un drapeau.", ". Flag important messages.")
                    else lang(". Tous les messages seront effacés, même avec un drapeau.", ". All messages will be cleared, including flagged ones."))
                else -> add(lang("Prochain nettoyage le ", "Next cleanup ") + autoCleanDate(state.next))
            }
        }
    }.joinToString("\n")
    if (details.isEmpty()) return
    Row(
        Modifier.fillMaxWidth().clickable(onClick = open).padding(horizontal = 14.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Icon(Icones.calendrier, "Auto-clean", tint = if (soon || error.isNotEmpty()) P.danger else P.accent, modifier = Modifier.size(18.dp))
        Text(details, color = P.texteFort, fontSize = 12.sp, lineHeight = 16.sp, fontWeight = if (soon) FontWeight.Bold else FontWeight.Normal)
    }
}

@Composable
private fun PolicyRow(title: String, selected: Boolean, select: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().clip(forme(14.dp)).clickable(onClick = select, role = Role.RadioButton).padding(vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        RadioButton(selected, onClick = null, colors = RadioButtonDefaults.colors(selectedColor = P.accent, unselectedColor = P.textePale))
        Text(title, color = P.texteFort, fontSize = 15.sp)
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun AutoCleanSheet(id: String, name: String, close: () -> Unit) {
    LaunchedEffect(id) { AutoClean.request(id) }
    val state = AutoClean.states[id]
    val pending = id in AutoClean.pending
    val error = AutoClean.errors[id] ?: state?.error.orEmpty()
    var minutes by remember(id, state?.minutes) { mutableIntStateOf(state?.minutes ?: 0) }
    var keep by remember(id, state?.keepFlagged) { mutableStateOf(state?.keepFlagged ?: true) }
    var confirm by remember(id) { mutableStateOf(false) }
    var saving by remember(id) { mutableStateOf(false) }
    var expanded by remember(id) { mutableStateOf(false) }
    val changed = state != null && (minutes != state.minutes || (minutes > 0 && keep != state.keepFlagged))
    val enabled = state?.supported == true && !pending && !state.busy && error !in listOf("offline", "timeout", "unsupported")
    fun save() {
        confirm = false
        if (!enabled || !changed) return
        saving = true
        AutoClean.schedule(id, minutes, keep)
    }
    LaunchedEffect(pending, saving, state, error) {
        if (saving && !pending) {
            if (error.isEmpty() && !changed) close()
            saving = false
        }
    }
    ModalBottomSheet(onDismissRequest = close, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true), containerColor = P.menu) {
        Column(
            Modifier.fillMaxWidth().navigationBarsPadding().verticalScroll(rememberScrollState()).padding(horizontal = 20.dp).padding(bottom = 18.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text("Auto-clean", color = P.texteFort, fontWeight = FontWeight.Bold, fontSize = 22.sp)
            Text(name, color = P.textePale, fontSize = 14.sp)
            if (pending) LinearProgressIndicator(Modifier.fillMaxWidth(), color = P.accent)
            if (!pending && (error.isNotEmpty() || state?.supported == false)) {
                Text(autoCleanError(error.ifEmpty { "unsupported" }), color = P.texteFort)
                if (error in listOf("offline", "timeout", "failure")) {
                    TextButton(onClick = { AutoClean.request(id) }) { Text(lang("Réessayer", "Retry"), color = P.accent) }
                }
            }
            if (state?.supported == true) {
                if (state.last > 0) Text(lang("Dernier nettoyage le ", "Last cleanup ") + autoCleanDate(state.last), color = P.textePale)
                if (state.next > 0 && state.minutes > 0) Text(lang("Prochain nettoyage le ", "Next cleanup ") + autoCleanDate(state.next), color = P.textePale)
                Text(lang("Fréquence", "Frequency"), color = P.texteFort, fontWeight = FontWeight.SemiBold)
                Box {
                    OutlinedButton(enabled = enabled, onClick = { expanded = true }) { Text(autoCleanInterval(minutes) + " ▾", color = P.texteFort) }
                    DropdownMenu(expanded, onDismissRequest = { expanded = false }, containerColor = P.menu) {
                        for (option in AutoCleanState.intervals) {
                            DropdownMenuItem(text = { Text(autoCleanInterval(option), color = if (option == minutes) P.accent else P.texteFort) },
                                onClick = { minutes = option; expanded = false })
                        }
                    }
                }
                if (minutes > 0) {
                    Column {
                        PolicyRow(lang("Tout effacer sauf les messages marqués", "Clear all except flagged messages"), keep) { if (enabled) keep = true }
                        PolicyRow(lang("Tout effacer", "Clear all"), !keep) { if (enabled) keep = false }
                    }
                    Text(if (keep) lang("Appuie longuement sur un message ou une photo, puis touche le drapeau pour le conserver.",
                        "Long-press a message or photo and tap the flag to keep it.")
                    else lang("Les messages marqués seront aussi effacés.", "Flagged messages will also be cleared."), color = P.textePale)
                }
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                    TextButton(onClick = close) { Text(t("Annuler"), color = P.texteFort) }
                    Button(enabled = changed && enabled, onClick = { if (minutes > 0) confirm = true else save() }) { Text(t("Appliquer")) }
                }
            }
        }
    }
    if (confirm) {
        val period = autoCleanInterval(minutes)
        AlertDialog(
            containerColor = P.menu, onDismissRequest = { confirm = false },
            title = { Text(lang("Activer Auto-clean ?", "Enable Auto-clean?"), color = P.texteFort) },
            text = {
                Text("$name\n\n" + lang("À chaque intervalle de $period, le serveur effacera les messages de cette conversation connus du pont dans Jasette et sur ton compte du service, sans les retirer aux autres participants. Cette action est irréversible.",
                    "Every $period the server will clear the messages known to this bridge in Jasette and on your service account, without removing it for other participants. This cannot be undone.") +
                    "\n\n" + if (keep) lang("Les messages marqués seront conservés.", "Flagged messages will be kept.")
                    else lang("Même les messages marqués seront effacés.", "Even flagged messages will be cleared."), color = P.texteFort)
            },
            confirmButton = { TextButton(enabled = enabled, onClick = ::save) { Text(lang("Activer", "Enable"), color = P.danger) } },
            dismissButton = { TextButton(onClick = { confirm = false }) { Text(t("Annuler"), color = P.texteFort) } },
        )
    }
}
