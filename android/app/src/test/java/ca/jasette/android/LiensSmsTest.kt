package ca.jasette.android

import org.junit.Assert.*
import org.junit.Test

class LiensSmsTest {
    private val numero = "+14185550123"
    private val google = Conv("123", "Alex", "Google", false, 0, false, false, false, "", emptyList(),
        false, false, false, "(418) 555-0123")
    private val local = google.copy(id = "sms-42", name = numero, number = numero, preview = "SMS")
    private val relais = "sms:" + RelaisSms.id("test", 42, numero)
    private val personne = Personne("p", listOf("i:9", google.id, "m:1"), google.id)
    private val carte = ContactPerso("Alex Test", "photo.jpg")

    private fun liens(
        sms: Boolean = true, googleFils: List<Conv> = listOf(google), telephone: List<Conv> = listOf(local),
        groupes: List<Personne> = listOf(personne), refus: List<Refus> = emptyList(),
        exclue: String = "", retours: Map<String, String> = emptyMap(),
    ) = LiensSms.calculer(sms, if (sms) telephone else googleFils, googleFils, "test", retours,
        groupes, refus, emptySet()) { it == exclue }

    @Test fun contactFavorisEtHead() {
        val liens = liens()
        val marques = listOf(google.id, "i:9", relais)
        assertEquals(listOf(local.id, "i:9"), marques.map(liens::fil).distinct())
        assertEquals(google.id, liens.identite(local.id))
        assertEquals(google.id, liens.googleDe(local.id))
        assertEquals(carte, liens.contacts(mapOf(google.id to carte))[local.id])
        val p = liens.personnes(listOf(personne)).single()
        assertEquals(listOf("i:9", local.id, "m:1"), p.convs)
        assertEquals(local.id, p.principal)
        assertEquals(google.id, personne.principal)
        assertEquals("SMS", listOf(google, local).single { it.id == liens.fil(google.id) }.preview)
    }

    @Test fun retourGoogleAvecMarquesSms() {
        for (source in listOf(local.id, relais)) {
            val p = Personne("p", listOf("i:9", source), source)
            val liens = liens(false, groupes = listOf(p), retours = mapOf(source to CacheMarques.empreinteNumero(numero)))
            assertEquals(google.id, liens.fil(source))
            assertEquals(source, liens.identite(google.id))
            assertEquals(google.id, liens.personnes(listOf(p)).single().principal)
            assertEquals(carte, liens.contacts(mapOf(source to carte))[google.id])
            assertEquals(source, liens(false).fil(source))
        }
    }

    @Test fun jamaisParNomNiParNumeroAmbigu() {
        for (l in listOf(
            liens(googleFils = listOf(google.copy(number = ""))),
            liens(googleFils = listOf(google.copy(group = true))),
            liens(googleFils = listOf(google, google.copy(id = "456"))),
            liens(telephone = listOf(local, local.copy(id = "sms-43"))),
            liens(telephone = listOf(local.copy(archived = true))),
            liens(exclue = google.id), liens(exclue = local.id),
            liens(refus = listOf("m:1" to local.id)),
            liens(groupes = listOf(personne, Personne("q", listOf(local.id, "m:2")))),
        )) assertEquals(google.id, l.fil(google.id))
    }

    @Test fun relaisVerifieEtFilRecycle() {
        val l = liens(googleFils = emptyList())
        assertEquals(local.id, l.fil(relais))
        assertEquals(relais, l.identite(local.id))
        for (id in listOf("sms:" + RelaisSms.id("autre", 42, numero),
            "sms:" + RelaisSms.id("test", 42, "+14185550124"))) assertEquals(id, l.fil(id))
    }
}
