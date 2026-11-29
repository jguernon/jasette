package ca.jasette.android

import android.app.Application
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

/**
 * An automatic sender's avatar (RegroupementAuto.groupe): the
 * detection runs even when the three boxes are unchecked, with the same
 * exclusions, and the manual correction wins; the notifications image
 * (Raccourcis.kt, `imageGroupe`).
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class AvatarGroupeAutoTest {
    private val ctx: Application get() = RuntimeEnvironment.getApplication()

    // A Google Messages short code (SMS): a single code is enough.
    private fun conv(id: String, preview: String, fromMe: Boolean = false) = Conv(
        id = id, name = id, preview = preview, fromMe = fromMe, time = 1000, unread = true, group = false, rcs = false,
        color = "", members = emptyList(), readOnly = false, archived = false, e2ee = false, number = id,
    )

    @After
    fun menage() {
        for (id in listOf("72345", "72346")) Marques.oublier(id)
        Depot.messages.clear()
    }

    @Test
    fun detecteeCasesDecochees() {
        Marques.charger(ctx)
        RegroupementAuto.charger(ctx)
        for (g in GroupeAuto.entries) RegroupementAuto.choisir(ctx, g, false)
        val c = conv("72345", "Votre code est 482913")
        assertFalse(RegroupementAuto.unActif)
        // Nothing is grouped, but the avatar knows its group.
        assertNull(RegroupementAuto.groupeActif(c))
        assertEquals(GroupeAuto.CODES, RegroupementAuto.groupe(c))
        // A conversation where I wrote, or an ordinary message: nothing.
        assertNull(RegroupementAuto.groupe(conv("72346", "Votre code est 482913", fromMe = true)))
        assertNull(RegroupementAuto.groupe(conv("72346", "Salut, on se voit demain?")))
        // The manual correction wins, box checked or not.
        Marques.corrigerGroupe(c.id, "aucun")
        assertNull(RegroupementAuto.groupe(c))
        Marques.corrigerGroupe(c.id, "avis")
        assertEquals(GroupeAuto.AVIS, RegroupementAuto.groupe(c))
        // A favorite is never classified, even corrected.
        Marques.basculerFavori(c.id)
        assertTrue(RegroupementAuto.horsClassement(c))
        assertNull(RegroupementAuto.groupe(c))
        Marques.basculerFavori(c.id)
        assertEquals(GroupeAuto.AVIS, RegroupementAuto.groupe(c))
        // Box checked: grouped.
        RegroupementAuto.choisir(ctx, GroupeAuto.AVIS, true)
        assertEquals(GroupeAuto.AVIS, RegroupementAuto.groupeActif(c))
        RegroupementAuto.choisir(ctx, GroupeAuto.AVIS, false)
    }

    @Test
    fun imageDesNotifications() {
        for (g in GroupeAuto.entries) for (ega in listOf(false, true)) {
            val b = imageGroupe(g, ega)
            assertEquals(256, b.width)
            assertEquals(256, b.height)
            // Kept: the same image the next time.
            assertSame(b, imageGroupe(g, ega))
            // The pixels aren't checked here: Robolectric's native rendering doesn't
            // load from this disk (the space in the path); only that the
            // drawing goes through and the image is kept.
        }
    }
}
