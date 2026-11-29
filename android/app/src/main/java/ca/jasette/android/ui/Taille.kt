package ca.jasette.android.ui

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.sp

/**
 * « Liste des conversations plus grosse » (Settings → Appearance, under the
 * message text slider): names, previews, times and Head titles
 * one and a half points bigger. Device-specific.
 */
object Taille {
    var listeGrosse by mutableStateOf(false)
        private set
    private var charge = false

    fun charger(ctx: Context) {
        if (charge) return
        charge = true
        listeGrosse = ctx.getSharedPreferences("affichage", Context.MODE_PRIVATE).getBoolean("liste_grosse", false)
    }

    fun choisir(ctx: Context, v: Boolean) {
        listeGrosse = v
        ctx.getSharedPreferences("affichage", Context.MODE_PRIVATE).edit().putBoolean("liste_grosse", v).apply()
    }

    /** [base] enlarged by one and a half points if the list is "bigger". */
    fun liste(base: Float): TextUnit = (if (listeGrosse) base + 1.5f else base).sp
}
