package ca.jasette.android

import ca.jasette.android.ui.Pages
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** Threads: its ids, its capabilities, and its login window, apart from Instagram's. */
class ThreadsTest {
    @Test
    fun identifiantsEtCapacites() {
        assertEquals(Service.THREADS, Service.de("h:340282366841710300001"))
        assertEquals(Service.INSTAGRAM.ordinal + 1, Service.THREADS.ordinal)
        assertTrue(Service.THREADS.modifieMessages && Service.THREADS.retireMessages && Service.THREADS.reactions)
        assertFalse(Service.THREADS.fichiers)
        assertFalse(Service.THREADS.creeGroupes || Service.THREADS.archiveNatif || Service.THREADS.accepte("delete"))
        assertTrue(Service.THREADS.serveurSeulement)
    }

    @Test
    fun pagesDeConnexion() {
        for (u in listOf("https://www.threads.com/", "https://www.threads.com", "https://www.threads.com/?x=1", "https://www.threads.com/messages")) {
            assertTrue(u, Pages.threadsConnecte(u))
        }
        for (u in listOf(
            "https://www.threads.com/login", "https://www.threads.com/login/?next=%2F", "https://www.threads.com/challenge/abc",
            "https://www.instagram.com/", "https://www.threads.com.exemple.net/", "http://www.threads.com/",
        )) assertFalse(u, Pages.threadsConnecte(u))
        // Never Instagram's cookies.
        assertTrue(Pages.THREADS_DOMAINES.none { "instagram" in it })
    }

    @Test
    fun personnesTrouvees() {
        assertTrue(Service.THREADS.cherchePersonnes && Service.THREADS.nouvelles)
        // A person without a conversation: the part after « h: » goes back as is in `new`.
        assertEquals(Service.THREADS, Service.de("h:nouveau:63000000001"))
        assertEquals("nouveau:63000000001", "h:nouveau:63000000001".removePrefix(Service.THREADS.prefixe))
        // Threads answers after the others: its people still show.
        val l = (1..10).map { "i:$it" to "Insta $it" } + (1..3).map { "h:nouveau:$it" to "Threads $it" }
        val vues = partEgale(l, 8).map { it.first }
        assertEquals(listOf("i:1", "i:2", "i:3", "i:4", "i:5", "h:nouveau:1", "h:nouveau:2", "h:nouveau:3"), vues)
        assertEquals(l.take(4), partEgale(l.take(4), 8))
    }
}
