package com.toolbox.mobile

import com.toolbox.mobile.data.ImagegenPresets
import com.toolbox.mobile.data.TransferModels
import com.toolbox.mobile.updater.Updater
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class CoreLogicTest {
    @Test
    fun versionCompare() {
        assertTrue(Updater.isNewer("0.2.10", "0.2.9"))
        assertTrue(Updater.isNewer("0.3.0", "0.2.9"))
        assertFalse(Updater.isNewer("0.2.0", "0.2.0"))
        assertFalse(Updater.isNewer("0.1.9", "0.2.0"))
        assertTrue(Updater.isNewer("1.0.0-beta", "0.9.9"))
        assertFalse(Updater.isNewer("0.2.0-rc1", "0.2.0"))
    }

    @Test
    fun normalizeLink() {
        assertEquals("http://192.168.1.5:8080/abc/", TransferModels.normalizeLink("http://192.168.1.5:8080/abc"))
        assertEquals("http://192.168.1.5:8080/abc/", TransferModels.normalizeLink("  扫到：http://192.168.1.5:8080/abc/ \n"))
        assertNull(TransferModels.normalizeLink("不是链接"))
        assertNull(TransferModels.normalizeLink(""))
    }

    @Test
    fun safeName() {
        assertEquals("clip.mp4", TransferModels.safeName("C:\\Users\\me\\clip.mp4", "x"))
        assertEquals("photo.png", TransferModels.safeName("../photo.png", "x"))
        assertEquals("a_b.jpg", TransferModels.safeName("a:b.jpg", "x"))
        assertEquals("fallback", TransferModels.safeName("...", "fallback"))
        assertEquals("fallback", TransferModels.safeName("  ", "fallback"))
    }

    @Test
    fun sizes() {
        val s1 = ImagegenPresets.computeSize("1:1", "1K")
        assertEquals(1024, s1.width)
        assertEquals(1024, s1.height)
        val s2 = ImagegenPresets.computeSize("16:9", "4K")
        assertTrue(s2.width % 16 == 0 && s2.height % 16 == 0)
        assertTrue(s2.width <= 3840 && s2.height <= 3840)
        assertTrue(s2.width.toLong() * s2.height <= 8294400L)
        val s3 = ImagegenPresets.computeSize("21:9", "4K")
        assertTrue(s3.width <= 3840 && s3.width.toLong() * s3.height <= 8294400L)
        assertEquals("低（快）", ImagegenPresets.optionLabel(ImagegenPresets.qualities, "low"))
    }
}
