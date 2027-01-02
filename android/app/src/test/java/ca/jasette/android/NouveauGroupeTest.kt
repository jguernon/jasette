package ca.jasette.android

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

class NouveauGroupeTest {
    @Test
    fun messengerProfilsSepares() {
        val s = Service.MESSENGER
        val deux = ChoixNouveau().avecFiltre(s, "2").basculerGroupe()
        assertTrue(deux.montreId("m:2~40"))
        assertFalse(deux.montreId("m:40"))
        assertFalse(deux.montreId("i:2~40"))
        assertEquals("m:2~40", ChoixNouveau.membreDeConv(conv("m:2~40")))
        val unMembre = deux.basculer("m:2~40", "Alex")
        assertSame(unMembre, unMembre.avecFiltre(s, "1"))
        assertSame(unMembre, unMembre.basculer("m:41", "Sam"))
        assertEquals(listOf("2~40", "2~41"), unMembre.basculer("m:2~41", "Sam").membres)
        val premier = ChoixNouveau().commencer("m:40", "Alex")!!
        assertFalse(premier.montreId("m:2~40"))
        assertSame(premier, premier.basculer("m:2~41", "Sam"))
    }

    @Test
    fun comptesGroupesEtNumeros() {
        for ((s, a, b) in listOf(
            Triple(Service.WHATSAPP, "17@s.whatsapp.net", "18@s.whatsapp.net"),
            Triple(Service.SIGNAL, "+15550101", "+15550102"),
            Triple(Service.TELEGRAM, "u17", "u18"),
        )) {
            val p = s.prefixe
            val choix = ChoixNouveau().avecFiltre(s, "3").basculerGroupe()
            assertFalse(choix.montreId("$p$a"))
            assertTrue(choix.montreId("${p}3~$a"))
            assertEquals("${p}3~$a", ChoixNouveau.membreDeConv(conv("${p}3~$a")))
            val un = choix.basculer("${p}3~$a", "A")
            assertSame(un, un.basculer("$p$b", "B"))
            assertEquals(listOf("3~$a", "3~$b"), un.basculer("${p}3~$b", "B").membres)
        }
        assertTrue(ChoixNouveau.idGroupe("t:3~g17"))
    }

    @Test
    fun numeroEtNomDeCompte() {
        val v = org.json.JSONObject("""{"ev":"comptes","items":[
            {"id":"1","name":"Sam","address":"s@example.test"},
            {"id":"3","name":"Alex","address":" "},
            {"id":"3"},{"id":"0"},{"id":"x"}
        ]}""")
        prefixerMeta(v, Service.MESSENGER)
        val l = CompteServ.lire(v, Service.MESSENGER.prefixe)
        assertEquals(listOf("1 - s@example.test", "2 - Alex"), l.map { it.libelle })
        assertEquals("3", l[1].id)
        assertEquals("2", l[1].rang)
        assertEquals("3", numeroCompte("m:3~40"))
        val choix = ChoixNouveau().avecFiltre(Service.MESSENGER, l[1].id)
        assertTrue(choix.montreId("m:3~40"))
        assertFalse(choix.montreId("m:2~40"))
    }

    @Test
    fun pucesEtGroupe() {
        var c = ChoixNouveau()
        assertTrue("pas de groupe sur « Tout »", c.filtre == null && !c.groupeOffert)
        c = c.avecFiltre(Service.X)
        assertFalse("X ne crée pas de groupe", c.groupeOffert)
        assertSame(c, c.basculerGroupe())
        c = c.avecFiltre(Service.WHATSAPP).basculerGroupe()
        assertTrue(c.groupe)
        assertTrue(!c.montre(Service.X) && c.montre(Service.WHATSAPP))
        // « Tout » exits group mode.
        assertFalse(c.avecFiltre(null).groupe)
        // The first person sets the service.
        c = c.basculer("w:15145550101@s.whatsapp.net", "Ana")
        assertEquals(Service.WHATSAPP, c.filtre)
        assertTrue(!c.pucePermise(null) && !c.pucePermise(Service.SIGNAL))
        assertSame(c, c.avecFiltre(Service.SIGNAL))
        assertSame("un seul service par groupe", c, c.basculer("s:+15145550102", "Bob"))
        assertSame("un groupe n'est pas une personne", c, c.basculer("w:1203630000@g.us", "Un groupe"))
        c = c.basculer("w:+15145550103", "+15145550103")
        assertTrue(c.pret)
        assertEquals(listOf("15145550101@s.whatsapp.net", "+15145550103"), c.membres)
        // Tapping them again removes them; nobody left: the chips come back.
        c = c.basculer("w:15145550101@s.whatsapp.net", "")
        assertFalse(c.pret)
        c = c.basculer("w:+15145550103", "")
        assertTrue(c.choisis.isEmpty() && c.pucePermise(null) && c.pucePermise(Service.SIGNAL))
        // Leaving group mode forgets everyone.
        c = c.avecFiltre(Service.MESSENGER).basculer("m:100", "Cy").basculerGroupe()
        assertTrue(!c.groupe && c.choisis.isEmpty())
    }

    @Test
    fun smsDuTelephone() {
        val c = ChoixNouveau(sms = true).avecFiltre(Service.GOOGLE)
        assertFalse("les SMS du téléphone ne créent pas de groupe", c.groupeOffert)
        assertTrue(ChoixNouveau().avecFiltre(Service.GOOGLE).groupeOffert)
    }

    @Test
    fun idsDeGroupe() {
        assertTrue(ChoixNouveau.idGroupe("w:1203630000@g.us"))
        assertFalse(ChoixNouveau.idGroupe("w:15145550101@s.whatsapp.net"))
        assertTrue(ChoixNouveau.idGroupe("t:g123") && ChoixNouveau.idGroupe("t:c123") && !ChoixNouveau.idGroupe("t:u123"))
        assertTrue(ChoixNouveau.idGroupe("s:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="))
        assertFalse(ChoixNouveau.idGroupe("s:6f1c2c43-6c1f-4d0b-9e0c-0a1b2c3d4e5f"))
        assertFalse(ChoixNouveau.idGroupe("m:100") || ChoixNouveau.idGroupe("5145550101"))
        assertFalse(ChoixNouveau.nommeGroupes(Service.INSTAGRAM))
    }

    private fun conv(id: String, groupe: Boolean = false, numero: String = "") = Conv(
        id = id, name = "N", preview = "", fromMe = false, time = 0, unread = false, group = groupe, rcs = false,
        color = "", members = emptyList(), readOnly = false, archived = false, e2ee = false, number = numero,
    )

    @Test
    fun appuiLong() {
        // From « Tout »: the group starts on the person's service.
        val c = ChoixNouveau().commencer("w:15145550101@s.whatsapp.net", "Ana")!!
        assertTrue(c.groupe)
        assertEquals(Service.WHATSAPP, c.filtre)
        assertEquals(listOf("w:15145550101@s.whatsapp.net" to "Ana"), c.choisis)
        // Another person of the same service: added; again: removed.
        val d = c.commencer("w:15145550102@s.whatsapp.net", "Bob")!!
        assertEquals(2, d.choisis.size)
        assertEquals(1, d.commencer("w:15145550102@s.whatsapp.net", "Bob")!!.choisis.size)
        // Another service while a group is under way: starts over there.
        assertEquals(Service.TELEGRAM, d.commencer("t:u42", "Cy")!!.verrou)
        // Never a group, nor a service without groups.
        assertEquals(null, ChoixNouveau().commencer("w:123@g.us", "G"))
        assertEquals(null, ChoixNouveau().commencer("x:99", "X"))
    }

    @Test
    fun membreDeConv() {
        assertEquals("5145550101", ChoixNouveau.membreDeConv(conv("42", numero = "5145550101")))
        assertEquals(null, ChoixNouveau.membreDeConv(conv("42")))
        assertEquals("m:100", ChoixNouveau.membreDeConv(conv("m:100")))
        assertEquals("w:1514@s.whatsapp.net", ChoixNouveau.membreDeConv(conv("w:1514@s.whatsapp.net")))
        assertEquals(null, ChoixNouveau.membreDeConv(conv("w:1203@g.us")))
        assertEquals("t:u42", ChoixNouveau.membreDeConv(conv("t:u42")))
        assertEquals(null, ChoixNouveau.membreDeConv(conv("t:g42")))
        assertEquals(null, ChoixNouveau.membreDeConv(conv("i:340282366")))
        assertEquals(null, ChoixNouveau.membreDeConv(conv("m:100", groupe = true)))
    }
}
