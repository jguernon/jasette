package ca.jasette.android

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import org.json.JSONArray
import org.json.JSONObject

/**
 * Snapchat (EXPERIMENTAL, pont-snapchat/INTEGRATION.md §4), like the desktop's
 * src/snapchat.rs. On the phone, a server-only service: its bridge runs on the
 * Jasette server and the login (warning, web.snapchat.com window) happens on the
 * computer. Here: its stop states (`locked`, `relogin_required`,
 * `unavailable`) and their bilingual text, the media placeholder in the UI
 * language, JPEG/PNG photos only. Never retried by Jasette.
 */
object Snapchat {
    /** The bridge's text for received photos and videos (pont-snapchat/commandes.go). */
    const val TEXTE_MEDIA = "📷 Média Snapchat — ouvrez Snapchat pour le voir / Snapchat media — open Snapchat to see it"

    /** One of the three stop states, as the bridge sent it. */
    data class Blocage(val etat: String, val raison: String, val texte: String) {
        /** The text in the UI language (the bridge's « français / English »). */
        val texteAffiche: String
            get() = moitie(texte, Langue.anglais).ifEmpty {
                when (etat) {
                    "locked" -> t("Snapchat a bloqué l'accès : Jasette s'est arrêté.")
                    "relogin_required" -> t("Snapchat demande de vous reconnecter.")
                    else -> t("Snapchat est indisponible.")
                }
            }

        /** `unavailable`: why, in a few words (null otherwise). */
        val raisonAffichee: String?
            get() = if (etat != "unavailable") null else when (raison) {
                "node_missing" -> t("Node.js manquant")
                "helper" -> t("module Snapchat introuvable")
                "bundle_download" -> t("téléchargement de Snapchat Web impossible")
                "bundle_incompatible" -> t("Snapchat Web a changé (mise à jour de Jasette requise)")
                "bundle_missing" -> t("Snapchat Web incomplet")
                "instance" -> t("déjà ouvert ailleurs")
                else -> null
            }

        /** The full line: text, and the reason for `unavailable`. */
        val ligne: String get() = raisonAffichee?.let { "$texteAffiche ($it)" } ?: texteAffiche
    }

    /** The current stop state (kept until `ready` or a new login on the computer). */
    var blocage by mutableStateOf<Blocage?>(null)

    /**
     * A Snapchat event, before the common handling. True: a stop state,
     * handled (the caller marks the service not connected, keeping its
     * conversations). Errors and the media placeholder are put in the UI language.
     */
    fun recevoir(v: JSONObject): Boolean {
        when (v.chaine("ev")) {
            "state" -> when (val e = v.chaine("state")) {
                "locked", "relogin_required", "unavailable" -> {
                    blocage = Blocage(e, v.chaine("reason"), v.chaine("text"))
                    return true
                }
                "ready", "connecting", "pairing", "unpaired" -> blocage = null
            }
            "error" -> if (v.chaine("text").isNotEmpty()) v.put("text", moitie(v.chaine("text"), Langue.anglais))
            "message", "messages", "conversation", "conversations" -> traduireMedia(v)
        }
        return false
    }

    /** « français / English »: one half. A text without « / » stays whole. */
    fun moitie(texte: String, anglais: Boolean): String {
        val i = texte.indexOf(" / ")
        if (i <= 0 || i + 3 >= texte.length) return texte
        return (if (anglais) texte.substring(i + 3) else texte.substring(0, i)).trim()
    }

    /** Snapchat takes JPEG or PNG photos only (experimental). */
    fun photoPermise(mime: String): Boolean = mime == "image/jpeg" || mime == "image/png"

    private fun traduireMedia(x: Any?) {
        when (x) {
            is JSONObject -> for (k in x.keys().asSequence().toList()) {
                val v = x.opt(k)
                if (v == TEXTE_MEDIA) x.put(k, moitie(TEXTE_MEDIA, Langue.anglais)) else traduireMedia(v)
            }
            is JSONArray -> for (i in 0 until x.length()) {
                val v = x.opt(i)
                if (v == TEXTE_MEDIA) x.put(i, moitie(TEXTE_MEDIA, Langue.anglais)) else traduireMedia(v)
            }
        }
    }
}
