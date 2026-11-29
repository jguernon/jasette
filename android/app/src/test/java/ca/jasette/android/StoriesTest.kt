package ca.jasette.android

import android.app.Application
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

/** Contacts' stories (Stories.kt, Marques.kt, PROTOCOLE.md §5.15). */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class StoriesTest {
    private val ctx: Application get() = RuntimeEnvironment.getApplication()

    @Test
    fun cercle() {
        val m = 1_000_000L
        assertTrue(cercleVisible(500, m + 1, false, null, m))
        // Expired, already seen, or already opened from Jasette: nothing.
        assertFalse(cercleVisible(500, m, false, null, m))
        assertFalse(cercleVisible(500, m + 1, true, null, m))
        assertFalse(cercleVisible(500, m + 1, false, 500, m))
        // A story more recent than the opened one: the ring comes back.
        assertTrue(cercleVisible(600, m + 1, false, 500, m))
        // Unknown time (Facebook): visible until it is opened (1).
        assertTrue(cercleVisible(0, m + 1, false, null, m))
        assertFalse(cercleVisible(0, m + 1, false, 1, m))
    }

    @Test
    fun purgeEtUnion() {
        val m = 10 * STORIES_OUVERTES_DUREE
        val vieux = m - STORIES_OUVERTES_DUREE - 1
        assertEquals(mapOf("i:1" to m), nettoyerStoriesOuvertes(mapOf("i:1" to m, "i:2" to vieux, "" to m), m))
        assertEquals(
            mapOf("i:1" to m, "m:3" to m - 5),
            unirStoriesOuvertes(mapOf("i:1" to m - 1, "m:3" to m - 5), mapOf("i:1" to m), m),
        )
    }

    private fun trame(stories: Boolean?, ouvertes: String?, version: Int, id: Long? = null): JSONObject {
        val o = JSONObject("""{"head":[],"favoris":[],"epingles":[],"archives":[],"privees":[],"version":$version}""")
        if (stories != null) o.put("stories", stories)
        if (ouvertes != null) o.put("stories_ouvertes", JSONObject(ouvertes))
        if (id != null) o.put("id", id)
        return o
    }

    @Test
    fun synchronisation() {
        Marques.charger(ctx)
        val envoyees = ArrayList<JSONObject>()
        Marques.brancher("empreinte") { envoyees += it; true }
        val maint = System.currentTimeMillis()
        Marques.recu(trame(true, """{"i:42":${maint - 1000}}""", 3))
        assertTrue(Marques.stories)
        // An event from the Instagram bridge (ids already prefixed): i:42's story is more recent.
        Stories.recevoir(
            JSONObject().put("ev", "stories").put(
                "items",
                org.json.JSONArray().put(
                    JSONObject().put("conv", "i:42").put("latest", maint).put("until", maint + 3_600_000)
                        .put("seen", false).put("link", "https://www.instagram.com/stories/camille/").put("service", "instagram"),
                ),
            ),
            Service.INSTAGRAM,
        )
        val s = Stories.active("i:42")
        assertNotNull(s)
        // Opened: the ring disappears, and the full mark goes to the server.
        Marques.storyOuverte("i:42", s!!.latest)
        assertNull(Stories.active("i:42"))
        val m = envoyees.last().getJSONObject("marques")
        assertEquals(maint, m.getJSONObject("stories_ouvertes").getLong("i:42"))
        assertTrue(m.getBoolean("stories"))
        // A server older than §5.15: ours stay.
        Marques.recu(trame(null, null, 4, id = m.getLong("id")))
        assertTrue(Marques.stories)
        assertEquals(maint, Marques.storiesOuvertes["i:42"])
        // Unchecked: everything is forgotten.
        Marques.choisirStories(false)
        Stories.regle(false)
        assertNull(Stories.active("i:42"))
        Marques.brancher(null, null)
    }
}
