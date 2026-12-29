package ca.jasette.android.ui

import android.content.Intent
import android.net.Uri
import android.widget.Toast
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.ui.graphics.Color
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.Depot
import ca.jasette.android.Marques
import ca.jasette.android.Service
import org.json.JSONObject
import ca.jasette.android.R
import ca.jasette.android.plier
import ca.jasette.android.t

// Only catalogue identifiers are saved. Never read a name or URL from a conversation.
internal enum class Assistant(val titre: String, val url: String, val logo: Int, val paquets: List<String> = emptyList()) {
    DOT("ChatGPT Dots", "https://chatgpt.com/dots", R.drawable.service_chatgpt, listOf("com.openai.chatgpt")),
    GROK("Grok Bot", "https://grok.com/bot", R.drawable.service_grok, listOf("ai.x.grok.bot", "ai.x.grok")),
    MUSE("Muse · Meta", "https://muse.ai/", R.drawable.service_muse, listOf("com.facebook.aura", "com.facebook.stella")),
    CLAUDE("Claude", "https://claude.ai/new", R.drawable.service_claude);

    val visage get() = when (this) {
        DOT -> R.drawable.visage_dots
        GROK -> R.drawable.visage_grok
        MUSE -> R.drawable.visage_muse
        CLAUDE -> logo
    }

    val fond get() = when (this) {
        DOT -> Color(0xFF91B8F3)
        GROK -> Color(0xFFF1F2F5)
        MUSE -> Color(0xFFF9F7F2)
        CLAUDE -> Color.Transparent
    }

    companion object {
        fun externe(id: String) = when (id) {
            GROK.fil -> GROK
            MUSE.fil -> MUSE
            else -> null
        }
        fun profil(id: String) = entries.firstOrNull { it != CLAUDE && it.fil == id }
    }

    val bouton get() = when (this) {
        DOT -> t("Ouvrir dans ChatGPT")
        GROK -> t("Ouvrir dans Grok")
        MUSE -> t("Ouvrir dans Muse")
        CLAUDE -> titre
    }

    // Only use fixed, app-specific destinations. Muse's website redirects to Chrome.
    fun lienNatif(paquet: String) = when {
        this == DOT && paquet == "com.openai.chatgpt" -> url
        this == GROK && paquet == "ai.x.grok" -> url
        else -> null
    }

    fun ouvrir(ctx: android.content.Context) {
        if (this == CLAUDE) {
            try {
                androidx.browser.customtabs.CustomTabsIntent.Builder().setShowTitle(true).build()
                    .launchUrl(ctx, Uri.parse(url))
            } catch (_: android.content.ActivityNotFoundException) {
                Toast.makeText(ctx, t("Navigateur indisponible"), Toast.LENGTH_SHORT).show()
            }
            return
        }
        fun lancer(intent: Intent): Boolean = try {
            ctx.startActivity(intent)
            true
        } catch (_: android.content.ActivityNotFoundException) {
            false
        } catch (_: SecurityException) {
            false
        }
        for (paquet in paquets) {
            val lien = lienNatif(paquet)
            if (lien != null && lancer(Intent(Intent.ACTION_VIEW, Uri.parse(lien)).setPackage(paquet))) return
            val accueil = ctx.packageManager.getLaunchIntentForPackage(paquet)
            if (accueil != null && lancer(accueil)) return
        }
        Toast.makeText(ctx, t("Application indisponible") + " · " + titre, Toast.LENGTH_LONG).show()
    }

    val cle get() = when (this) {
        DOT -> "dots"
        GROK -> "grok-bot"
        else -> name.lowercase()
    }
    val fil get() = if (this == CLAUDE) "y:claude" else "y:assistant:$cle"
    fun ajouter() = Depot.commande(Service.CLAUDE, JSONObject().put("cmd", "assistant_add").put("conv", cle))
    fun basculer(ids: Set<String>) = if (name in ids) ids - name else ids + name
}

@Composable
internal fun ContactsIA(q: String, fermer: () -> Unit, ouvrir: (String) -> Unit) {
    val ctx = LocalContext.current
    val prefs = remember { ctx.getSharedPreferences("contacts_ia", 0) }
    var ids by remember { mutableStateOf(prefs.getStringSet("catalogue", emptySet()).orEmpty().toSet()) }
    var catalogue by remember { mutableStateOf(false) }
    val serveur = Service.CLAUDE in Depot.services
    fun visible(a: Assistant) = !Marques.estPrivee(a.fil) && !Marques.estEcartee(a.fil)
    fun ajoute(a: Assistant) = if (serveur) Depot.conv(a.fil) != null else a.name in ids
    fun profilDe(a: Assistant) = if (serveur && a != Assistant.CLAUDE) Depot.conv(a.fil) else null
    fun titre(a: Assistant) = profilDe(a)?.let { ca.jasette.android.nomAffiche(it) } ?: a.titre
    @Composable fun ligne(a: Assistant, ajout: Boolean) {
        Row(
            Modifier.fillMaxWidth().clickable {
                if (serveur) {
                    if (visible(a) && ajoute(a) && Assistant.externe(a.fil) != null) {
                        fermer()
                        ouvrir(a.fil)
                    } else if (!Depot.pret(Service.CLAUDE)) {
                        Toast.makeText(ctx, t("Pas de connexion au serveur Jasette."), Toast.LENGTH_SHORT).show()
                    } else if (visible(a)) {
                        val existe = ajoute(a)
                        if (!existe) a.ajouter()
                        catalogue = false
                        fermer()
                        if (existe) ouvrir(a.fil)
                    }
                } else if (ajout) {
                    ids = a.basculer(ids)
                    prefs.edit().putStringSet("catalogue", ids).apply()
                    catalogue = false
                } else {
                    a.ouvrir(ctx)
                }
            }.padding(horizontal = 12.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            val profil = profilDe(a)
            if (profil != null) Avatar(profil, 32.dp, badge = false)
            else Image(painterResource(a.visage), null, Modifier.cadreAvatar(32.dp).background(a.fond))
            Column(Modifier.weight(1f)) {
                Text(titre(a), color = P.texteFort, fontWeight = FontWeight.SemiBold)
                Text(if (profil != null && !profil.readOnly && Depot.pret(Service.CLAUDE)) "${a.titre} · ${t("Connecté")}" else if (serveur && a == Assistant.DOT) "ChatGPT Dots · Jasette" else if (serveur && a == Assistant.CLAUDE) "Jasette · MCP" else if (a.paquets.isNotEmpty()) a.bouton else Uri.parse(a.url).host.orEmpty(), color = P.textePale, fontSize = 12.sp)
            }
            Text(if (serveur && ajoute(a)) t("Ouvrir") else if (!ajout) "↗" else if (ajoute(a)) t("Retirer") else t("Ajouter"), color = P.accent)
        }
    }
    Column {
        if (q.isEmpty()) TextButton(onClick = { catalogue = true }) {
            Text(t("＋ Ajouter un assistant"), color = P.accent)
        }
        for (a in Assistant.entries) if (visible(a) && ajoute(a) && (plier(a.titre).contains(q) || plier(titre(a)).contains(q))) ligne(a, false)
    }
    if (catalogue) AlertDialog(
        containerColor = P.surface,
        onDismissRequest = { catalogue = false },
        title = { Text(t("Ajouter un assistant"), color = P.texteFort) },
        text = { Column { for (a in Assistant.entries) if (visible(a)) ligne(a, true) } },
        confirmButton = { TextButton(onClick = { catalogue = false }) { Text(t("Fermer")) } },
    )
}

@Composable
internal fun CarteNavigateurDot(nom: String, domaine: String) {
    val ctx = LocalContext.current
    val ouvrir = { Assistant.DOT.ouvrir(ctx) }
    val forme = androidx.compose.foundation.shape.RoundedCornerShape(20.dp)
    Column(Modifier.widthIn(max = 310.dp), verticalArrangement = Arrangement.spacedBy(5.dp)) {
        Surface(onClick = ouvrir, shape = forme, color = P.surface) {
            Row(Modifier.fillMaxWidth().padding(14.dp), verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Text("🌐", fontSize = 26.sp)
                Column {
                    Text(t("Fureteur de") + " " + nom, color = P.texteFort, fontWeight = FontWeight.SemiBold)
                    Text("ChatGPT Dots", color = P.textePale, fontSize = 13.sp)
                }
            }
        }
        Surface(shape = forme, color = P.surface) {
            Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    Text("🔑", fontSize = 26.sp)
                    Column {
                        Text(if (domaine == "accounts.google.com") t("Se connecter à Google") else t("Connexion au site"),
                            color = P.texteFort, fontWeight = FontWeight.SemiBold)
                        Text(domaine, color = P.textePale, fontSize = 13.sp)
                    }
                }
                FilledTonalButton(onClick = { Assistant.DOT.ouvrir(ctx) }, modifier = Modifier.fillMaxWidth(),
                    colors = ButtonDefaults.filledTonalButtonColors(containerColor = P.texteFort.copy(alpha = 0.12f),
                        contentColor = P.texteFort)) { Text(Assistant.DOT.bouton) }
            }
        }
    }
}
