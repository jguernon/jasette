package ca.jasette.android.ui

import android.graphics.Bitmap
import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [30, 35])
class MoodWallpaperTest {
    @Test fun decodesWallpaperAfterReadingItsBounds() {
        val app = RuntimeEnvironment.getApplication()
        val file = File(app.cacheDir, "mood-test.jpg")
        val sample = Bitmap.createBitmap(128, 64, Bitmap.Config.ARGB_8888)
        file.outputStream().use { check(sample.compress(Bitmap.CompressFormat.JPEG, 90, it)) }
        val loaded = requireNotNull(loadWallpaper(app, file.path, 0))
        assertEquals(128, loaded.width)
        assertEquals(64, loaded.height)
    }
}
