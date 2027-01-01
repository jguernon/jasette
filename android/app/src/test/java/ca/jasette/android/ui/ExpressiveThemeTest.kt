package ca.jasette.android.ui

import android.content.Context
import android.os.Build
import androidx.compose.material3.dynamicDarkColorScheme
import androidx.compose.material3.dynamicLightColorScheme
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.unit.dp
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [30, 35])
class ExpressiveThemeTest {
    @Test
    fun persistedThemeAndContrast() {
        val context = RuntimeEnvironment.getApplication()
        val settings = context.getSharedPreferences("reglages", Context.MODE_PRIVATE)
        assertEquals(Theme.SOMBRE, Theme.depuis(null))
        assertEquals(Theme.SOMBRE, Theme.depuis("unknown"))
        for (theme in Theme.entries) assertEquals(theme, Theme.depuis(theme.id))
        Apparence.charger(context)
        val previous = Apparence.theme
        try {
            for (theme in listOf(Theme.EXPRESSIVE, Theme.EXPRESSIVE_DARK)) {
                Apparence.choisirTheme(theme)
                assertEquals(theme.id, settings.getString("theme", null))
                verifyColors(context, theme == Theme.EXPRESSIVE_DARK)
            }
        } finally {
            Apparence.choisirTheme(previous)
        }
    }

    private fun verifyColors(context: Context, dark: Boolean) {
        Apparence.charger(context)
        assertTrue(P.expressive && P.clair != dark && P.plein)
        assertFalse(P.retro || P.carre)
        assertEquals(21.dp, rayon(16.dp))
        assertEquals(999.dp, rayon(999.dp))

        fun contrast(foreground: Color, background: Color) {
            val f = foreground.luminance()
            val b = background.luminance()
            assertTrue("$foreground on $background", (maxOf(f, b) + 0.05f) / (minOf(f, b) + 0.05f) >= 4.5f)
        }
        for (base in listOf(P.fond, P.fil, P.menu, P.surface, P.selection)) {
            for (text in listOf(P.texteFort, P.texte, P.textePale, P.accent)) contrast(text, base)
        }
        contrast(P.surAccent, P.accentPlein)
        contrast(P.surSelection, P.selection)
        contrast(P.jourTexte, P.jourFond)
        contrast(Color.White, P.avatarDefaut)
        if (dark) {
            assertEquals("expressive_dark", Apparence.theme.id)
            for (base in listOf(P.fond, P.ecran, P.fil, P.barre, P.liste)) assertEquals(Color.Black, base)
        }
        if (Build.VERSION.SDK_INT >= 31) {
            val system = if (dark) dynamicDarkColorScheme(context) else dynamicLightColorScheme(context)
            assertEquals(system.primary, P.accentPlein)
            assertEquals(system.secondaryContainer, Apparence.expressiveScheme.secondaryContainer)
            assertEquals(system.tertiaryContainer, P.jourFond)
        } else {
            assertEquals(couleur(if (dark) 0xd0bcff else 0x6638cb), P.accentPlein)
        }
    }
}
