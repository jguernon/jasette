package ca.jasette.android

import android.app.Application
import android.content.ComponentName
import android.content.Intent
import android.net.Uri
import android.provider.Telephony
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class RoleSmsTest {
    private val ctx: Application get() = RuntimeEnvironment.getApplication()

    @Test fun contratsDuRoleSurLesDeuxVariantes() {
        val pm = ctx.packageManager
        fun nom(classe: Class<*>) = ComponentName(ctx, classe)
        assertEquals("android.permission.BROADCAST_SMS", pm.getReceiverInfo(nom(ReceptionSms::class.java), 0).permission)
        assertEquals("android.permission.BROADCAST_WAP_PUSH", pm.getReceiverInfo(nom(ReceptionMms::class.java), 0).permission)
        assertEquals("android.permission.SEND_RESPOND_VIA_MESSAGE", pm.getServiceInfo(nom(ReponseSms::class.java), 0).permission)
        assertFalse(pm.getReceiverInfo(nom(ResultatSms::class.java), 0).exported)
        assertFalse(pm.getReceiverInfo(nom(ResultatMms::class.java), 0).exported)
        for (schema in listOf("sms", "smsto", "mms", "mmsto")) {
            val uri = Uri.parse("$schema:%2B15555550101?body=texte")
            val intention = Intent(Intent.ACTION_SENDTO, uri).setPackage(ctx.packageName)
            assertEquals(RedactionSms::class.java.name, pm.resolveActivity(intention, 0)?.activityInfo?.name)
            assertEquals("+15555550101", destinataireSms(intention))
            val reponse = Intent("android.intent.action.RESPOND_VIA_MESSAGE", uri).setPackage(ctx.packageName)
            assertEquals(ReponseSms::class.java.name, pm.resolveService(reponse, 0)?.serviceInfo?.name)
        }
    }

    @Test fun badgeSmsSuitLeLanceurChoisi() {
        val alias = ComponentName(ctx, "ca.jasette.android.LanceurBlanc")
        val pm = ctx.packageManager
        val initial = pm.getComponentEnabledSetting(alias)
        fun appliquer(etat: Int) {
            pm.setComponentEnabledSetting(alias, etat, android.content.pm.PackageManager.DONT_KILL_APP)
            ca.jasette.android.ui.chargerIconeApp(ctx)
        }
        try {
            appliquer(android.content.pm.PackageManager.COMPONENT_ENABLED_STATE_ENABLED)
            assertEquals(R.drawable.service_sms_blanc, ca.jasette.android.ui.iconeConv("sms-42", Service.GOOGLE))
            appliquer(android.content.pm.PackageManager.COMPONENT_ENABLED_STATE_DISABLED)
            assertEquals(R.drawable.service_sms, ca.jasette.android.ui.iconeConv("sms-42", Service.GOOGLE))
            assertEquals(R.drawable.service_google, ca.jasette.android.ui.iconeService(Service.GOOGLE))
        } finally {
            appliquer(initial)
        }
    }

    @Test fun unSeulNumeroSansCodesNiRedirection() {
        for (lien in listOf("smsto:111;222", "sms:111%2C222", "sms:*123%23", "sms:abc", "tel:123", "sms:")) {
            assertNull(lien, destinataireSms(Intent(Intent.ACTION_SENDTO, Uri.parse(lien))))
        }
        assertEquals("+15555550101", numeroSms("+1 (555) 555-0101"))
    }

    @Test fun sansRoleAucuneEcriture() {
        assertFalse(RoleSms.actif(ctx))
        assertTrue(runCatching { EffacementSms.selection(ctx, 1, null) }.isFailure)
        assertTrue(runCatching { EffacementSms.supprimer(ctx, 1, listOf(EffacementSms.Ligne(false, 2, 1))) }.isFailure)
        assertTrue(runCatching { EnvoiTelephone.envoyer(ctx, "15555550101", "test", -1) }.isFailure)
        assertNull(ctx.contentResolver.query(Telephony.Sms.CONTENT_URI, null, null, null, null))
    }

    @Test fun marquesDuTelephoneRestentLocales() {
        Marques.charger(ctx)
        val envoyees = ArrayList<org.json.JSONObject>()
        Marques.brancher("test") { envoyees.add(it); true }
        Marques.recu(org.json.JSONObject("""{"version":3,"favoris":["sms-900","remote"]}"""))
        assertFalse("sms-900" in Marques.favoris)
        Marques.basculerFavori("sms-123")
        val trame = envoyees.last().getJSONObject("marques")
        assertFalse(trame.toString().contains("sms-123"))
        assertTrue(trame.getJSONArray("favoris").toString().contains("remote"))
        Marques.recu(trame.put("version", 4))
        assertTrue("sms-123" in Marques.favoris)
    }

    @Test fun notificationMms() {
        // M-Notification.ind, transaction id, version, personal, size, expiry, location.
        fun notification(url: String) = byteArrayOf(140.toByte(), 130.toByte(), 152.toByte(), 65, 0,
            141.toByte(), 146.toByte(), 138.toByte(), 128.toByte(), 142.toByte(), 1, 100,
            136.toByte(), 3, 129.toByte(), 1, 60, 131.toByte()) + url.toByteArray() + byteArrayOf(0)
        val url = "https://carrier.invalid/mms/123"
        assertEquals(url, MmsTelephone.adresse(notification(url)))
        assertNull(MmsTelephone.adresse(notification("file:///data/example")))
        assertNull(MmsTelephone.adresse(notification("https://user@carrier.invalid/")))
    }
}
