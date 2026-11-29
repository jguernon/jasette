package ca.jasette.android.ui

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue

/**
 * « Pastille sur l'onglet Canaux » and « Pastille sur l'onglet Archives »
 * (Settings → Appearance): unchecked, the tab no longer has an unread badge
 * in the rail or the bottom bar. Checked by default; device-specific
 * ("affichage" preferences, like [Taille]).
 */
object Pastilles {
    var canaux by mutableStateOf(true)
        private set
    var archives by mutableStateOf(true)
        private set
    private var charge = false

    fun charger(ctx: Context) {
        if (charge) return
        charge = true
        val p = ctx.getSharedPreferences("affichage", Context.MODE_PRIVATE)
        canaux = p.getBoolean("pastille_canaux", true)
        archives = p.getBoolean("pastille_archives", true)
    }

    fun choisirCanaux(ctx: Context, v: Boolean) {
        canaux = v
        ctx.getSharedPreferences("affichage", Context.MODE_PRIVATE).edit().putBoolean("pastille_canaux", v).apply()
    }

    fun choisirArchives(ctx: Context, v: Boolean) {
        archives = v
        ctx.getSharedPreferences("affichage", Context.MODE_PRIVATE).edit().putBoolean("pastille_archives", v).apply()
    }
}
