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
}
