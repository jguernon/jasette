package ca.jasette.android

import com.google.android.mms.pdu_alt.PduComposer
import com.google.android.mms.pdu_alt.PduParser
import com.google.android.mms.pdu_alt.SendReq
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class EnvoiMmsTest {
    @Test fun pduPhotoEtVideoAvecLegende() {
        val ctx = RuntimeEnvironment.getApplication()
        for (type in listOf("image/jpeg", "video/mp4", "video/3gpp")) {
            val contenu = ByteArray(1024) { it.toByte() }
            val req = EnvoiMms.composer("+14185550123", contenu, type, "Été")
            val bytes = requireNotNull(PduComposer(ctx, req).make())
            val lu = PduParser(bytes, false).parse() as SendReq
            assertEquals("+14185550123", lu.to.single().string)
            assertEquals(3, lu.body.partsNum)
            assertEquals(type, String(lu.body.getPart(1).contentType))
            assertArrayEquals(contenu, lu.body.getPart(1).data)
            assertEquals("Été", String(lu.body.getPart(2).data))
        }
    }
}
