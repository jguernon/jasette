package ca.jasette.android

import org.json.JSONObject

/**
 * The version published on the site: `version.json`, next to the APK
 * (https://jonathanguernon.net/jasette/telecharger/version.json), written by
 * paquets/empaqueter.sh from the signed release APK:
 *
 *     {"versionCode": 10112, "versionName": "1.0.0 (112)",
 *      "url": "https://jonathanguernon.net/jasette/telecharger/jasette-1.0.0.apk?v=10112",
 *      "sha256": "…64 hex digits…", "taille": 56623104,
 *      "notes": {"fr": "…", "en": "…"}}
 *
 * Nothing Android here (only org.json): that's what the unit tests test.
 */
data class VersionDispo(
    val versionCode: Long,
    val versionName: String,
    val url: String,
    val sha256: String,
    /** In bytes; 0 if the file doesn't say. */
    val taille: Long,
    val notesFr: String,
    val notesEn: String,
) {
    /** The notes in the wanted language (the other one if that one is missing). */
    fun notes(anglais: Boolean): String =
        if (anglais) notesEn.ifBlank { notesFr } else notesFr.ifBlank { notesEn }

    companion object {
        /** The only host from which Jasette accepts an APK (Jonathan's site, over HTTPS). */
        const val HOTE = "jonathanguernon.net"
        const val ADRESSE_VERSION = "https://$HOTE/jasette/telecharger/version.json"

        private val HEX64 = Regex("^[0-9a-f]{64}$")

        /**
         * Reads `version.json`; null if it is unreadable or dubious: no
         * positive versionCode, an address other than https://jonathanguernon.net/…,
         * or a SHA-256 that doesn't have 64 hex digits.
         */
        fun lire(json: String): VersionDispo? {
            val o = try {
                JSONObject(json)
            } catch (_: Exception) {
                return null
            }
            val code = o.optLong("versionCode", 0L)
            if (code <= 0L) return null
            val url = o.optString("url", "").trim()
            if (!adresseSure(url)) return null
            val sha = o.optString("sha256", "").trim().lowercase()
            if (!HEX64.matches(sha)) return null
            val notes = o.optJSONObject("notes")
            return VersionDispo(
                versionCode = code,
                versionName = o.optString("versionName", "").trim().ifEmpty { code.toString() },
                url = url,
                sha256 = sha,
                taille = o.optLong("taille", 0L).coerceAtLeast(0L),
                notesFr = notes?.optString("fr", "")?.trim().orEmpty(),
                notesEn = notes?.optString("en", "")?.trim().orEmpty(),
            )
        }

        /** HTTPS only, and only on [HOTE] (no subdomain or other port). */
        fun adresseSure(url: String): Boolean {
            val u = try {
                java.net.URI(url)
            } catch (_: Exception) {
                return false
            }
            return u.scheme.equals("https", ignoreCase = true) &&
                u.host.equals(HOTE, ignoreCase = true) &&
                u.port == -1 && u.userInfo == null && !u.path.isNullOrEmpty()
        }

        /** Is the published version newer than the installed one? (only the versionCode counts) */
        fun plusRecente(publiee: VersionDispo?, installee: Long): Boolean =
            publiee != null && publiee.versionCode > installee
    }
}
