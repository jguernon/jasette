package ca.jasette.android.ui

import org.junit.Assert.*
import org.junit.Test

class CustomMoodTest {
    @Test fun wireFormat() {
        val token = "0123456789abcdef0123456789abcdef"
        val wire = "c1:123456:abcdef:100:30:w:$token"
        val value = requireNotNull(CustomMood.parse(wire))
        assertEquals(wire,value.id)
        assertEquals("@mood/$token",value.key)
        assertTrue(value.id.toByteArray().size <= 64)
        assertEquals(CustomMood(),CustomMood.parse(CustomMood().id))
        assertEquals(0xffffffL,CustomMood.ink(0))
        assertEquals(0L,CustomMood.ink(0xffffff))
        assertEquals(0xabcdefL,value.received)
    }
    @Test fun invalidWallpaperIdsAndSettings() {
        for (s in listOf(null,"rose_bebe","c1:123456:abcdef:101:30:w:-","c1:123456:abcdef:100:31:b:-","c1:123456:abcdef:0:0:w:../../test")) {
            assertNull(CustomMood.parse(s))
        }
    }
}
