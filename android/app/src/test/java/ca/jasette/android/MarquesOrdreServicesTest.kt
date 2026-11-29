package ca.jasette.android

import android.app.Application
import android.content.Context
import ca.jasette.android.ui.ServicesCaches
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

/**
 * The `ordre_services` mark (Marques.kt, PROTOCOLE.md §5.5): the order chosen
 * before sharing ("affichage" preferences) is picked up, sent once to a
 * server that has none; after that the mark is authoritative.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class MarquesOrdreServicesTest {
    private val ctx: Application get() = RuntimeEnvironment.getApplication()

    private fun trame(ordre: List<String>?, version: Int, id: Long? = null): JSONObject {
        val o = JSONObject("""{"head":[],"favoris":["a"],"epingles":[],"archives":[],"privees":[],"version":$version}""")
        if (ordre != null) o.put("ordre_services", JSONArray(ordre))
        if (id != null) o.put("id", id)
        return o
    }

    private fun ordreEnvoye(t: JSONObject): List<String> =
        t.getJSONObject("marques").getJSONArray("ordre_services").let { a -> List(a.length()) { a.getString(it) } }

    @Test
    fun migrationPuisMarque() {
        // The order from before sharing, kept by ServicesCaches.
        ctx.getSharedPreferences("affichage", Context.MODE_PRIVATE).edit()
            .putString("ordre_services", "signal,google,signal,").commit()
        Marques.charger(ctx)
        assertEquals(listOf("signal", "google"), Marques.ordreServices)
        assertEquals(listOf(Service.SIGNAL, Service.GOOGLE), ServicesCaches.ordonnes().take(2))

        val envoyees = ArrayList<JSONObject>()
        // A server older than the mark: the order stays here, nothing goes out for it.
        Marques.brancher("empreinte") { envoyees += it; true }
        Marques.recu(trame(null, 3))
        assertEquals(listOf("signal", "google"), Marques.ordreServices)
        assertTrue(envoyees.isEmpty())

        // The server is updated, with no order yet: ours goes out, once.
        Marques.brancher("empreinte") { envoyees += it; true }
        Marques.recu(trame(emptyList(), 3))
        assertEquals(1, envoyees.size)
        assertEquals(listOf("signal", "google"), ordreEnvoye(envoyees.last()))
        val id = envoyees.last().getJSONObject("marques").getLong("id")
        Marques.recu(trame(listOf("signal", "google"), 4, id))
        assertEquals(1, envoyees.size)

        // Kept in the marks: read back as is, even if "affichage" changes.
        ctx.getSharedPreferences("affichage", Context.MODE_PRIVATE).edit()
            .putString("ordre_services", "x").commit()
        Marques.charger(ctx)
        assertEquals(listOf("signal", "google"), Marques.ordreServices)

        // Another device changes the order: the mark is authoritative, nothing goes out again.
        Marques.brancher("empreinte") { envoyees += it; true }
        Marques.recu(trame(listOf("x", "telegram", "x", ""), 5))
        assertEquals(listOf("x", "telegram"), Marques.ordreServices)
        assertEquals(listOf(Service.X, Service.TELEGRAM), ServicesCaches.ordonnes().take(2))
        assertEquals(1, envoyees.size)

        // The arrows: the full order goes to the server.
        ServicesCaches.echanger(Service.X, Service.TELEGRAM)
        val l = ordreEnvoye(envoyees.last())
        assertEquals(Service.entries.size, l.size)
        assertEquals(listOf("telegram", "x"), l.take(2))
        assertFalse(Marques.ordreServices.isEmpty())
        Marques.brancher(null, null)
    }

    @Test
    fun sansServeurOrdreLocal() {
        Marques.charger(ctx)
        assertTrue(Marques.ordreServices.isEmpty())
        Marques.brancher(null, null)
        ServicesCaches.echanger(Service.GOOGLE, Service.MESSENGER)
        Marques.charger(ctx)
        assertEquals(listOf(Service.MESSENGER, Service.GOOGLE), ServicesCaches.ordonnes().take(2))
    }
}
