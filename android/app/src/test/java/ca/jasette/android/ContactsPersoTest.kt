package ca.jasette.android

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The card's pencil: the `contacts_perso` mark (same cases as src/personne.rs) and the choice of the target Google contact. */
class ContactsPersoTest {
    private val w = "w:14185551234@s.whatsapp.net"

    @Test
    fun nettoyageEtFil() {
        val m = ContactsPerso.lire(
            JSONObject("""{"123":{"nom":" Maman ","photo":"/srv/media/contacts/ab.jpg","google":true},"m:9":{},"x":3,"s:1":{"nom":"a\nb","photo":"/p.jpg"}}"""),
        )
        assertEquals(2, m.size)
        assertEquals(ContactPerso("Maman", "/srv/media/contacts/ab.jpg", true), m["123"])
        // A name with a line break is emptied; the photo stays.
        assertEquals(ContactPerso("", "/p.jpg"), m["s:1"])
        // Round trip: only the useful fields go out.
        val o = ContactsPerso.json(m)
        val e = o.getJSONObject("123")
        assertEquals(listOf("Maman", "/srv/media/contacts/ab.jpg", true), listOf(e.get("nom"), e.get("photo"), e.get("google")))
        assertFalse(o.getJSONObject("s:1").has("google"))
        assertEquals(m, ContactsPerso.lire(o))
        assertTrue(ContactsPerso.nettoyer(mapOf("w:1" to ContactPerso("é".repeat(200)))).isEmpty())
    }

    @Test
    fun cleEtApplication() {
        var perso = emptyMap<String, ContactPerso>()
        val p = listOf(Personne("p1", listOf("123", w, "m:9"), principal = w))
        val g = listOf("123", w)
        // Nothing yet: the key is the main one.
        assertNull(ContactsPerso.de(perso, p, "123"))
        assertEquals(w, ContactsPerso.cle(perso, p, g))
        // Set on the main one: applies to all of the person's conversations, not to the others.
        perso = ContactsPerso.poser(perso, w, "  Maman ", null, false)
        assertEquals("Maman", perso[w]?.nom)
        for (id in listOf("123", w, "m:9")) assertEquals(id, w, ContactsPerso.de(perso, p, id)?.first)
        assertNull(ContactsPerso.de(perso, p, "i:4"))
        // An entry on the conversation itself wins.
        assertEquals("Steph", ContactsPerso.de(perso + ("m:9" to ContactPerso("Steph")), p, "m:9")?.second?.nom)
        // The existing key is kept, even from another conversation.
        assertEquals(w, ContactsPerso.cle(perso, p, listOf("m:9")))
        // A photo; emptying the name keeps it; with nothing, the entry goes.
        perso = ContactsPerso.poser(perso, w, "Maman", "/m/contacts/a.jpg", true)
        perso = ContactsPerso.poser(perso, w, "", null, true)
        assertEquals(ContactPerso("", "/m/contacts/a.jpg", true), perso[w])
        assertTrue(ContactsPerso.poser(perso, w, "", "", false).isEmpty())
        // « Rétablir »: nothing left for the card, even if two entries touch it.
        val deux = perso + ("123" to ContactPerso("Mon Amour"))
        assertTrue(ContactsPerso.retablir(deux, p, g).isEmpty())
        // No person or main one: the anchor.
        assertEquals("123", ContactsPerso.cle(emptyMap(), emptyList(), g))
    }

    @Test
    fun relierLaFiche() {
        // Same number: linked by hand, without a main one.
        val p = ContactsPerso.relierFiche(emptyList(), listOf("123", w), "p1")
        assertEquals(listOf(Personne("p1", listOf("123", w))), p)
        // Alone: nothing to link.
        assertTrue(ContactsPerso.relierFiche(emptyList(), listOf("m:9"), "p2").isEmpty())
        // An existing person gains the free conversations, keeps its main one.
        val r = ContactsPerso.relierFiche(listOf(Personne("p3", listOf("123", "m:7"), "m:7")), listOf("123", w), "p4")
        assertEquals(listOf(Personne("p3", listOf("123", "m:7", w), "m:7")), r)
    }

    @Test
    fun recadrage() {
        assertEquals(Triple(150, 0, 600), ContactsPerso.carreCentre(900, 600))
        assertEquals(Triple(0, 100, 300), ContactsPerso.carreCentre(300, 500))
        assertEquals(1, ContactsPerso.echantillon(800))
        assertEquals(2, ContactsPerso.echantillon(1024))
        assertEquals(4, ContactsPerso.echantillon(3000))
        assertEquals(1, ContactsPerso.echantillon(100))
    }

    private fun num(n: String) = NumeroTel(n, Contacts.chiffres(n), Contacts.cle(Contacts.chiffres(n)), e164(n), true)

    @Test
    fun contactVise() {
        val contacts = listOf(
            ContactTel(7, "Stéphanie L.", listOf(num("+1 418 555 1234")), null, null),
            ContactTel(3, "Mon Amour", listOf(num("418-555-1234")), null, null),
            ContactTel(9, "Marc", listOf(num("+15145550000")), null, null),
        )
        // No number: nothing in the address book.
        assertEquals(CibleContact.SansNumero, ContactsGoogle.cible(emptyList(), contacts, "Maman", "moi@gmail.com"))
        // Two contacts carry the number: the one that already has this name, otherwise the oldest.
        assertEquals(CibleContact.Existant(3, "Mon Amour"), ContactsGoogle.cible(listOf("+14185551234"), contacts, "mon amour", null))
        assertEquals(CibleContact.Existant(3, "Mon Amour"), ContactsGoogle.cible(listOf("+14185551234"), contacts, "Maman", null))
        // The first number a contact carries wins.
        assertEquals(CibleContact.Existant(9, "Marc"), ContactsGoogle.cible(listOf("+33612345678", "+15145550000"), contacts, "M", null))
        // Nobody: a new contact, for the first number, in the given account.
        assertEquals(CibleContact.Nouveau("+33612345678", "moi@gmail.com"), ContactsGoogle.cible(listOf("+33612345678"), contacts, "Zoé", "moi@gmail.com"))
    }

    @Test
    fun numerosDeLaPersonne() {
        fun conv(id: String, number: String = "") = Conv(
            id = id, name = "X", preview = "", fromMe = false, time = 0, unread = false, group = false, rcs = false,
            color = "", members = emptyList(), readOnly = false, archived = false, e2ee = false, number = number,
            large = false, announce = false,
        )
        val convs = listOf(conv("m:9"), conv("123", "(418) 555-1234"), conv(w), conv("s:+15145550000")).associateBy { it.id }
        // Messenger has none; Google and WhatsApp, the same one (only once); Signal, its own.
        assertEquals(listOf("+14185551234", "+15145550000"), ContactsGoogle.numeros(listOf("m:9", "123", w, "s:+15145550000", "i:inconnue")) { convs[it] })
        assertTrue(ContactsGoogle.numeros(listOf("m:9")) { convs[it] }.isEmpty())
    }

    @Test
    fun comptesEtEntreesVenuesDAilleurs() {
        assertEquals("b@gmail.com", ContactsGoogle.comptePrincipal(mapOf("a@gmail.com" to 3, "b@gmail.com" to 40)))
        assertEquals("a@gmail.com", ContactsGoogle.comptePrincipal(mapOf("b@gmail.com" to 0, "a@gmail.com" to 0)))
        assertNull(ContactsGoogle.comptePrincipal(emptyMap()))
        val perso = mapOf("123" to ContactPerso("Maman", "", true), "m:9" to ContactPerso("Steph"))
        // Only "google" entries not yet applied.
        assertEquals(listOf("123"), ContactsGoogle.aAppliquer(perso, emptySet()).map { it.first })
        val faite = ContactsGoogle.signature("123", perso.getValue("123"))
        assertTrue(ContactsGoogle.aAppliquer(perso, setOf(faite)).isEmpty())
        // A new name: to reapply.
        assertEquals(1, ContactsGoogle.aAppliquer(mapOf("123" to ContactPerso("Mamie", "", true)), setOf(faite)).size)
        // A key's group: its person, the key first.
        assertEquals(listOf(w, "123", "m:9"), ContactsGoogle.groupeDe(w, listOf(Personne("p1", listOf("123", w, "m:9"), w))))
        assertEquals(listOf("123"), ContactsGoogle.groupeDe("123", emptyList()))
    }
}
