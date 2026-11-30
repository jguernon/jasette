package ca.jasette.android

import android.media.ExifInterface
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** Turning a camera photo upright before sending it. */
class RedresserTest {
    @Test
    fun rienANormal() {
        assertNull(Redresser.transformation(ExifInterface.ORIENTATION_NORMAL))
        assertNull(Redresser.transformation(ExifInterface.ORIENTATION_UNDEFINED))
    }

    @Test
    fun echantillon() {
        assertEquals(1, Redresser.echantillon(4000))
        assertEquals(1, Redresser.echantillon(4096))
        assertEquals(2, Redresser.echantillon(8160))
        assertEquals(4, Redresser.echantillon(12000))
    }
}
