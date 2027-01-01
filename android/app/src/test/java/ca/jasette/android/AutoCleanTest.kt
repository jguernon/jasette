package ca.jasette.android

import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test

class AutoCleanTest {
    @Test fun mixedServicesAndAttachments() {
        val response = JSONObject("""{"ev":"auto_clean","conv":"w:alpha","supported":true,
            "minutes":1440,"keep_flagged":true,"flags":["17","w:18",null],
            "removed":["19","20"],"last":1798751111000,"next":1798837511000}""")
        val state = AutoCleanState.parse(response, Service.WHATSAPP)
        assertTrue(state.supported)
        assertTrue(state.keepFlagged)
        assertEquals(setOf("w:17","w:18"), state.flags)
        assertEquals(86_400_000L, state.next - state.last)
        val photo = Msg.de(JSONObject("""{"id":"w:17","conv":"w:alpha","attachments":[{"media_id":"w:img"}]}"""))
        assertTrue(state.keep(photo))
        assertFalse(state.keep(photo.copy(id = "w:19")))
        assertTrue(state.keep(photo.copy(id = "w:19", conv = "w:other")))
        assertTrue(state.keep(photo.copy(id = "w:20", tmpId = "w:20")))
        assertEquals(setOf("19","20"), AutoCleanState.parse(response, Service.GOOGLE).removed)
        assertFalse(AutoCleanState.parse(JSONObject(), Service.WHATSAPP).supported)
    }

    @Test fun scheduleLabels() {
        assertEquals("24 h", autoCleanInterval(1440, false))
        assertEquals("30 min", autoCleanInterval(30, true))
        assertEquals("1 h", autoCleanInterval(60, true))
        assertEquals("7 jours", autoCleanInterval(10080, false))
        assertEquals("Off", autoCleanInterval(0, true))
    }
}
