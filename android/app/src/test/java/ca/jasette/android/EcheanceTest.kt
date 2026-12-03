package ca.jasette.android

import ca.jasette.android.ui.libelleEcheance
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Before
import org.junit.Test
import java.time.LocalDate

/** A point's due date, compact (ui/Continuite.kt, PROTOCOLE.md §10 bis). */
class EcheanceTest {
    private val auj = LocalDate.of(2026, 12, 2)
    private var avant = "fr"

    @Before
    fun garder() {
        avant = Langue.choix
    }

    @After
    fun remettre() {
        Langue.choisir(avant)
    }

    @Test
    fun francais() {
        Langue.choisir("fr")
        assertEquals("📅 aujourd'hui", libelleEcheance("2026-12-02", auj))
        assertEquals("📅 demain 17 h", libelleEcheance("2026-12-03T17:00", auj))
        assertEquals("📅 hier 9 h 30", libelleEcheance("2026-12-01T09:30", auj))
        assertEquals("📅 15 déc.", libelleEcheance("2026-12-15", auj))
        assertEquals("📅 5 janv. 2027 8 h", libelleEcheance("2027-01-05T08:00", auj))
    }

    @Test
    fun anglais() {
        Langue.choisir("en")
        assertEquals("📅 today", libelleEcheance("2026-12-02", auj))
        assertEquals("📅 tomorrow 5 PM", libelleEcheance("2026-12-03T17:00", auj))
        assertEquals("📅 today 12:15 PM", libelleEcheance("2026-12-02T12:15", auj))
        assertEquals("📅 yesterday 12 AM", libelleEcheance("2026-12-01T00:00", auj))
        assertEquals("📅 Dec 15", libelleEcheance("2026-12-15", auj))
        assertEquals("📅 Jan 5, 2027", libelleEcheance("2027-01-05", auj))
    }

    @Test
    fun illisible() {
        Langue.choisir("fr")
        assertNull(libelleEcheance("", auj))
        assertNull(libelleEcheance("bientôt", auj))
        assertNull(libelleEcheance("2026-13-45", auj))
        // A time that can't be read: the day alone.
        assertEquals("📅 demain", libelleEcheance("2026-12-03Tsoir", auj))
    }
}
