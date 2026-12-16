package ca.jasette.android.ui

import android.content.Context
import android.os.Handler
import android.os.Looper
import android.util.Log
import android.webkit.MimeTypeMap
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.Conv
import ca.jasette.android.Depot
import ca.jasette.android.Marques
import ca.jasette.android.Msg
import ca.jasette.android.Piece
import ca.jasette.android.Service
import ca.jasette.android.nomAffiche
import ca.jasette.android.plier
import ca.jasette.android.sansCitation
import ca.jasette.android.t
import java.io.File

/**
 * « Transférer » a message (long press, ui/Fil.kt), like the desktop's
 * (src/options.rs): its text without its quote, and the attachments already
 * downloaded (the others are left out), sent to another conversation; the
 * open conversation doesn't move.
 */
object Transfert {
    private const val JOURNAL = "jasette"
    private val principal = Handler(Looper.getMainLooper())

    private fun texte(m: Msg) = sansCitation(m.text).trim()

    /** The attachments already here as a local file. */
    private fun fichiers(m: Msg): List<Pair<File, Piece>> = m.attachments.mapNotNull { p ->
        Depot.medias[p.mediaId]?.let { File(it) }?.takeIf { it.isFile }?.let { it to p }
    }

    /** Is there something to forward (a text or a downloaded attachment)? */
    fun possible(m: Msg) = texte(m).isNotEmpty() || fichiers(m).isNotEmpty()

    /** Can [c] receive a forward? Not archived, private, a request, Claude, or read-only. */
    fun destination(c: Conv) =
        !c.readOnly && !c.request && c.service != Service.CLAUDE && c.service.accepte("send") && !Marques.estPrivee(c.id)

    /** Sends [m] into [dest]: the files are copied under their own name (the bridges name them by their path). */
    fun envoyer(ctx: Context, m: Msg, dest: String) {
        val sv = Service.de(dest)
        val tx = texte(m)
        val fs = if (sv.fichiers && sv.accepte("send_media")) fichiers(m) else emptyList()
        if (fs.isEmpty()) {
            Depot.envoyer(dest, tx)
            return
        }
        val appli = ctx.applicationContext
        Thread({
            val dossier = File(appli.cacheDir, "envoi").apply { mkdirs() }
            val pretes = ArrayList<Pair<File, Piece>>()
            for ((f, p) in fs) {
                if (f.length() > sv.limiteEnvoi) continue
                if (sv.photosSeulement && !ca.jasette.android.Snapchat.photoPermise(p.mime)) continue
                val ext = MimeTypeMap.getSingleton().getExtensionFromMimeType(p.mime)
                val nom = p.name.ifEmpty { "fichier" + (ext?.let { ".$it" } ?: "") }.replace('/', '_')
                try {
                    val copie = File(dossier, "${System.currentTimeMillis()}_$nom")
                    f.copyTo(copie, overwrite = true)
                    pretes.add(copie to p.copy(name = nom))
                } catch (e: Exception) {
                    Log.w(JOURNAL, "transfert de ${p.mediaId} : ${e.message}")
                }
            }
            principal.post {
                pretes.forEachIndexed { i, (f, p) ->
                    val avec = if (i == 0 && sv.texteAvecFichier) tx else ""
                    Depot.envoyerFichier(dest, f, p.mime, p.name, avec, null)
                }
                if (!sv.texteAvecFichier || pretes.isEmpty()) Depot.envoyer(dest, tx)
            }
        }, "jasette-transfert").start()
    }
}

/**
 * The « Transférer » picker: a search field and the recent conversations
 * (avatar, name, service logo). [choisir] receives the id and the name.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ChoixTransfert(m: Msg, fermer: () -> Unit, choisir: (String, String) -> Unit) {
    var filtre by remember { mutableStateOf("") }
    val q = plier(filtre.trim())
    val liste = Depot.boite
        .filter { Transfert.destination(it) && it.id != m.conv }
        .filter { c ->
            q.isEmpty() || plier(c.name).contains(q) || plier(nomAffiche(c)).contains(q) ||
                c.members.any { plier(it).contains(q) } || plier(c.service.court).contains(q)
        }
        .sortedByDescending { it.time }
        .take(60)
    ModalBottomSheet(onDismissRequest = fermer, containerColor = P.menu) {
        Text(
            t("Transférer"), color = P.texteFort, fontWeight = FontWeight.Bold, fontSize = 17.sp,
            modifier = Modifier.padding(horizontal = 20.dp, vertical = 4.dp),
        )
        ChampFiltre(filtre, focaliser = false, surSurface = true) { filtre = it }
        if (liste.isEmpty()) {
            Text(t("Aucun résultat"), color = P.textePale, fontSize = 14.sp, modifier = Modifier.padding(20.dp))
        }
        LazyColumn(Modifier.fillMaxWidth().heightIn(max = 460.dp)) {
            items(liste, key = { it.id }) { c ->
                val nom = nomAffiche(c).ifEmpty { c.members.joinToString(", ") }.ifEmpty { c.service.court }
                Row(
                    Modifier.fillMaxWidth().clickable { choisir(c.id, nom) }.padding(horizontal = 16.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Avatar(c, 44.dp, badge = false)
                    Spacer(Modifier.width(12.dp))
                    Column(Modifier.weight(1f)) {
                        Text(
                            nom, color = P.texteFort, fontWeight = FontWeight.SemiBold, fontSize = 16.sp,
                            maxLines = 1, overflow = TextOverflow.Ellipsis,
                        )
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            LogoConv(c.id, c.service, 14.dp)
                            Spacer(Modifier.width(6.dp))
                            Text(nomServiceConv(c.id, c.service), color = P.textePale, fontSize = 13.sp, maxLines = 1)
                        }
                    }
                }
            }
        }
        Spacer(Modifier.padding(12.dp))
    }
}
