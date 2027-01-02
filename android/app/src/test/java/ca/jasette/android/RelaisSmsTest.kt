package ca.jasette.android

import android.app.Application
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class RelaisSmsTest {
    private val ctx: Application get() = RuntimeEnvironment.getApplication()

    @Test fun consentementLieAuJumelage() {
        val config = ConfigServeur("essai", "a".repeat(64), "jeton-test", "Téléphone")
        ConfigServeur.garder(ctx, config)
        assertNull(RelaisSms.cle(ctx))
        RelaisSms.activer(ctx, true)
        val cle = requireNotNull(RelaisSms.cle(ctx))
        val id = RelaisSms.id(cle, 42, "+15555550101")
        assertTrue(id.matches(Regex("sms-42[.][a-f0-9]{24}")))
        assertNotEquals(id, RelaisSms.id(cle, 42, "+15555550102"))
        assertNotEquals(id, RelaisSms.id(cle, 41, "+15555550101"))
        RelaisSms.activer(ctx, false)
        assertNull(RelaisSms.cle(ctx))
        RelaisSms.activer(ctx, true)
        assertNotEquals(cle, RelaisSms.cle(ctx))
        ConfigServeur.garder(ctx, config.copy(empreinte = "b".repeat(64)))
        assertNull(RelaisSms.cle(ctx))
    }

    @Test fun envoiUniqueEtNumeros() {
        assertEquals("+15555550101", RelaisSms.numero("+1 (555) 555-0101"))
        for (n in listOf("911", "12345", "BANK", "5555555555,5555555556", "*21*15555550101#", "1".repeat(16))) {
            assertNull(RelaisSms.numero(n))
        }
        val p = RelaisSms.prefs(ctx)
        assertFalse(RelaisSms.reserver(p, ""))
        assertTrue(RelaisSms.reserver(p, "jasette_123456_1"))
        assertFalse(RelaisSms.reserver(RelaisSms.prefs(ctx), "jasette_123456_1"))
        assertTrue(RelaisSms.reserver(p, "jasette_123456_2"))
    }
}
