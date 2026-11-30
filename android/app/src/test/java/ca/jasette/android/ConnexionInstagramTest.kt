package ca.jasette.android

import ca.jasette.android.ui.idDeSessionInstagram
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** Instagram's account id read from its session cookie, when ds_user_id is missing. */
class ConnexionInstagramTest {
    @Test
    fun idDeLaSession() {
        assertEquals("1234567890", idDeSessionInstagram("1234567890%3AAbCdEf%3A12%3AAYc"))
        assertEquals("42", idDeSessionInstagram("\"42:abc:1\""))
        assertNull(idDeSessionInstagram(null))
        assertNull(idDeSessionInstagram("abc%3A12"))
        assertNull(idDeSessionInstagram(""))
    }
}
