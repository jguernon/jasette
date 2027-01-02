package ca.jasette.android

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue

/** What a swipe does on a list conversation. */
enum class ActionGeste(val cle: String) {
    REPONDRE("repondre"),
    ARCHIVER("archiver"),
    /** « Supprimer »: into Jasette's trash (Poubelle.kt); nothing is ever deleted at the service. */
    SUPPRIMER("supprimer"),
    RIEN("rien");

    companion object {
        // « poubelle »: the separate trash gesture of build 403, now « Supprimer ».
        fun de(cle: String?, defaut: ActionGeste) =
            if (cle == "poubelle") SUPPRIMER else entries.firstOrNull { it.cle == cle } ?: defaut
    }
}

/**
 * Settings → Gestures: the action for each side of the swipe in the list
 * (right = Reply, left = Archive by default). Kept in private
 * "gestes" SharedPreferences; they are Compose states, so the
 * list follows a change immediately.
 */
object Gestes {
    private const val PREFS = "gestes"
    private const val DROITE = "droite"
    private const val GAUCHE = "gauche"
    private const val IA_INVERSE = "ia_inverse"
    private var prefs: android.content.SharedPreferences? = null

    var droite by mutableStateOf(ActionGeste.REPONDRE)
        private set
    /** The AI points (the ✨ list): « Fait » on the left and « Plus tard » on the right, instead of the reverse. */
    var iaInverse by mutableStateOf(false)
        private set
    var gauche by mutableStateOf(ActionGeste.ARCHIVER)
        private set

    /**
     * The conversation to open with the cursor in the input field and the keyboard
     * open (« Répondre » swipe); the thread resets it to null once done.
     */
    var clavierPour by mutableStateOf<String?>(null)

    /** Reads the settings (only once; can be called from anywhere). */
    fun charger(ctx: Context) {
        if (prefs != null) return
        val p = ctx.applicationContext.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        prefs = p
        droite = ActionGeste.de(p.getString(DROITE, null), ActionGeste.REPONDRE)
        gauche = ActionGeste.de(p.getString(GAUCHE, null), ActionGeste.ARCHIVER)
        iaInverse = p.getBoolean(IA_INVERSE, false)
    }

    fun choisirIaInverse(oui: Boolean) {
        iaInverse = oui
        prefs?.edit()?.putBoolean(IA_INVERSE, oui)?.commit()
    }

    fun choisirDroite(a: ActionGeste) {
        droite = a
        prefs?.edit()?.putString(DROITE, a.cle)?.commit()
    }

    fun choisirGauche(a: ActionGeste) {
        gauche = a
        prefs?.edit()?.putString(GAUCHE, a.cle)?.commit()
    }
}

/**
 * Archive: everywhere. Google Messages and WhatsApp through their bridge (`archive`
 * command); the others through Jasette's archives (`Marques.archives`).
 * Only exception: a conversation that Messenger or Instagram themselves
 * put in their archives (coming from their archive folder) can only be
 * unarchived in their app.
 * Delete: Google Messages, Messenger and Instagram (`delete` command).
 * The menu and the swipes follow these two rules.
 */
val Conv.peutArchiver: Boolean get() = service.archiveNatif || !archived
val Conv.peutSupprimer: Boolean
    get() = (service == Service.GOOGLE && SmsJson.threadDe(id) == null) ||
        service == Service.MESSENGER || service == Service.INSTAGRAM

/** Why archiving or deleting isn't offered for this conversation (null if both are). */
val Conv.refusArchiverSupprimer: String?
    get() = when {
        !peutArchiver -> t("Archivée par le service : désarchive-la dans son app.")
        SmsJson.threadDe(id) != null -> null // The SMS dialog explains both choices.
        !peutSupprimer -> t("Supprimer : pas encore pour ce service.")
        else -> null
    }

/** The text of the « Supprimer la conversation » confirmation, depending on the service. */
val Conv.texteSuppression: String
    get() = when (service) {
        Service.MESSENGER -> t("Elle sera supprimée de Messenger, sur tous tes appareils. C'est définitif.")
        Service.INSTAGRAM -> t("Elle sera supprimée d'Instagram, sur tous tes appareils. C'est définitif.")
        else -> t("Elle sera supprimée de Google Messages, sur ton téléphone aussi. C'est définitif.")
    }
