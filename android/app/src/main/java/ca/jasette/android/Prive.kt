package ca.jasette.android

import android.content.ComponentName
import android.content.Context
import android.content.SharedPreferences
import android.content.pm.PackageManager
import android.os.SystemClock
import android.util.Base64
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import java.security.MessageDigest
import java.security.SecureRandom
import javax.crypto.SecretKeyFactory
import javax.crypto.spec.PBEKeySpec

/**
 * The Private list (like the desktop's src/prive.rs): the 6-digit code that
 * opens the Private view, and that view's lock.
 *
 * - The list itself is a mark ([Marques.privees], `privees` in §5.5),
 *   shared by the Jasette server. The code, however, never leaves the device:
 *   only its hash is kept, in the private "prive" SharedPreferences
 *   (PBKDF2WithHmacSHA256, random 16-byte salt), never the code in clear.
 * - After 5 wrong codes: increasing wait (30 s, then doubled at each
 *   error, 1 h at most). The count is kept: restarting the app doesn't erase it.
 * - The view relocks when it goes to the background ([PriveActivity]
 *   onStop) or after 1 minute without touching the screen ([DELAI_MS]).
 * - The « Jasette privé » launcher (activity-alias `.LanceurPrive`, padlock
 *   icon) is only enabled when the list is.
 */
object Prive {
    private const val PREFS = "prive"
    private const val ITERATIONS = 120_000
    const val CHIFFRES = 6
    const val DELAI_MS = 60_000L
    private const val ESSAIS_LIBRES = 5
    private const val LANCEUR = "ca.jasette.android.LanceurPrive"

    private var prefs: SharedPreferences? = null

    /** The Private list is enabled on this device (a code is set). */
    var actif by mutableStateOf(false)
        private set

    /** The Private view is open (right code given, not relocked yet). */
    var deverrouille by mutableStateOf(false)
        private set

    /** Last touch in the Private view (clock since boot). */
    private var activite = 0L

    fun charger(ctx: Context) {
        val p = ctx.applicationContext.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        prefs = p
        actif = !p.getString("hache", null).isNullOrEmpty() && !p.getString("sel", null).isNullOrEmpty()
    }

    private fun deriver(code: String, sel: ByteArray, iterations: Int): ByteArray {
        val spec = PBEKeySpec(code.toCharArray(), sel, iterations, 256)
        try {
            return SecretKeyFactory.getInstance("PBKDF2WithHmacSHA256").generateSecret(spec).encoded
        } finally {
            spec.clearPassword()
        }
    }

    private fun b64(o: ByteArray) = Base64.encodeToString(o, Base64.NO_WRAP)

    /** Sets (or replaces) the code; enables the list and its launcher. */
    fun poserCode(ctx: Context, code: String) {
        val sel = ByteArray(16).also { SecureRandom().nextBytes(it) }
        val h = deriver(code, sel, ITERATIONS)
        prefs?.edit()
            ?.putString("sel", b64(sel))
            ?.putString("hache", b64(h))
            ?.putInt("iterations", ITERATIONS)
            ?.putInt("echecs", 0)
            ?.putLong("attente_jusqu", 0L)
            ?.commit()
        actif = true
        poserLanceur(ctx, true)
    }

    /** Checks a code (constant-time comparison). Counts failures. */
    fun verifier(code: String): Boolean {
        val p = prefs ?: return false
        if (attente() > 0) return false
        val ok = try {
            val sel = Base64.decode(p.getString("sel", "") ?: "", Base64.NO_WRAP)
            val attendu = Base64.decode(p.getString("hache", "") ?: "", Base64.NO_WRAP)
            sel.isNotEmpty() && attendu.isNotEmpty() &&
                MessageDigest.isEqual(deriver(code, sel, p.getInt("iterations", ITERATIONS)), attendu)
        } catch (_: Exception) {
            false
        }
        if (ok) {
            if (p.getInt("echecs", 0) != 0) p.edit().putInt("echecs", 0).putLong("attente_jusqu", 0L).commit()
        } else {
            val n = p.getInt("echecs", 0) + 1
            val e = p.edit().putInt("echecs", n)
            if (n >= ESSAIS_LIBRES) {
                val secondes = (30L shl (n - ESSAIS_LIBRES).coerceAtMost(7)).coerceAtMost(3600L)
                e.putLong("attente_jusqu", System.currentTimeMillis() + secondes * 1000)
            }
            e.commit()
        }
        return ok
    }

    /** The seconds to wait before the next try (0: allowed). */
    fun attente(): Long {
        val reste = (prefs?.getLong("attente_jusqu", 0L) ?: 0L) - System.currentTimeMillis()
        return if (reste > 0) (reste + 999) / 1000 else 0
    }

    /** Disables the list here: the hash goes, the launcher too, the view closes. */
    fun desactiver(ctx: Context) {
        prefs?.edit()?.clear()?.commit()
        actif = false
        verrouiller()
        poserLanceur(ctx, false)
    }

    fun deverrouiller() {
        deverrouille = true
        activite = SystemClock.elapsedRealtime()
    }

    fun verrouiller() {
        deverrouille = false
    }

    /** A touch in the Private view: the timeout restarts. */
    fun toucher() {
        activite = SystemClock.elapsedRealtime()
    }

    /** More than a minute without a touch: true if it must relock. */
    fun expiree() = deverrouille && SystemClock.elapsedRealtime() - activite >= DELAI_MS

    /** The padlock launcher: enabled with the list, disabled with it. */
    fun poserLanceur(ctx: Context, oui: Boolean) {
        val etat = if (oui) PackageManager.COMPONENT_ENABLED_STATE_ENABLED else PackageManager.COMPONENT_ENABLED_STATE_DISABLED
        try {
            ctx.packageManager.setComponentEnabledSetting(
                ComponentName(ctx, LANCEUR), etat, PackageManager.DONT_KILL_APP,
            )
        } catch (e: Exception) {
            android.util.Log.w("jasette", "lanceur privé : ${e.message}")
        }
    }
}
