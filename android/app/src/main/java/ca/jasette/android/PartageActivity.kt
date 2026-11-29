package ca.jasette.android

import android.content.ContentResolver
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.core.content.IntentCompat
import androidx.core.content.pm.ShortcutManagerCompat
import ca.jasette.android.ui.EcranPartage
import ca.jasette.android.ui.JasetteTheme

/**
 * The target of Android's share menu (ACTION_SEND and ACTION_SEND_MULTIPLE):
 * a light, translucent window that rises over the originating app. There you
 * choose one or several recent conversations, add a message if you
 * want, and send; it then closes and the originating app comes back.
 *
 * Opened by a direct share shortcut ([Raccourcis]), the conversation
 * is already chosen (EXTRA_SHORTCUT_ID). Private conversations never
 * appear there.
 */
class PartageActivity : ComponentActivity() {

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.dark(0),
            navigationBarStyle = SystemBarStyle.dark(0),
        )
        super.onCreate(savedInstanceState)
        // The bridges (or the server connection): already running, or started here.
        // Depot.demarrer immediately shows the list kept on disk (CacheConvs).
        PontService.canaux(this)
        PontService.lancer(this)
        Depot.demarrer(this)
        Contacts.demarrer(this)
        val contenu = Partage.lire(intent, packageName)
        val choisie = intent.getStringExtra(ShortcutManagerCompat.EXTRA_SHORTCUT_ID)
            ?.takeIf { it.isNotEmpty() && !Marques.estPrivee(it) }
        setContent { JasetteTheme { EcranPartage(contenu, choisie) { finish() } } }
    }

    override fun onStop() {
        CacheConvs.ecrireMaintenant()
        super.onStop()
    }
}

/** What another app shares: a text (or a link), and files. */
class Partage(val texte: String, val sujet: String, val uris: List<Uri>) {
    val vide get() = texte.isBlank() && uris.isEmpty()

    companion object {
        fun lire(intent: Intent?, paquet: String): Partage {
            if (intent == null) return Partage("", "", emptyList())
            val textes = buildList {
                intent.getCharSequenceExtra(Intent.EXTRA_TEXT)?.let { add(it.toString()) }
                if (isEmpty()) intent.getCharSequenceArrayListExtra(Intent.EXTRA_TEXT)?.forEach { add(it.toString()) }
            }
            val sujet = intent.getCharSequenceExtra(Intent.EXTRA_SUBJECT)?.toString().orEmpty()
            val uris = LinkedHashSet<Uri>()
            when (intent.action) {
                Intent.ACTION_SEND ->
                    IntentCompat.getParcelableExtra(intent, Intent.EXTRA_STREAM, Uri::class.java)?.let { uris.add(it) }
                Intent.ACTION_SEND_MULTIPLE ->
                    IntentCompat.getParcelableArrayListExtra(intent, Intent.EXTRA_STREAM, Uri::class.java)?.let { uris.addAll(it) }
            }
            if (uris.isEmpty()) {
                intent.clipData?.let { cd -> for (i in 0 until cd.itemCount) cd.getItemAt(i).uri?.let { uris.add(it) } }
            }
            return Partage(
                texte = textes.joinToString("\n").trim(),
                sujet = sujet.trim(),
                uris = uris.filter { sure(it, paquet) },
            )
        }

        /**
         * Only other apps' content:// URIs: never a file:// nor a
         * file of Jasette itself (a malicious app could otherwise
         * have our private files sent to a contact).
         */
        private fun sure(u: Uri, paquet: String): Boolean =
            u.scheme == ContentResolver.SCHEME_CONTENT &&
                u.authority?.let { it != "$paquet.fichiers" && !it.startsWith("$paquet.") } == true
    }
}
