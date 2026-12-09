package app.automan.companion

import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.ImageDecoder
import android.net.Uri
import android.os.Build
import android.os.ext.SdkExtensions
import android.provider.MediaStore
import java.io.ByteArrayOutputStream
import java.nio.ByteBuffer
import kotlin.math.max

/**
 * Pictures for the model, picked on the task screen (Attachments) or
 * shared from another app (AskActivity), within what the core takes
 * (operator.Extra.Check): at most MAX, each at most MAX_SIDE pixels on its
 * longer side (more costs tokens and adds nothing), as a JPEG.
 */
object Pictures {

    const val MAX = 4 // operator.MaxImages
    private const val MAX_BYTES = 5 shl 20 // operator.MaxImageBytes
    private const val MAX_SIDE = 1568 // Claude's recommended longest side
    private const val JPEG_QUALITY = 85

    /** A picture as the model takes it, and a thumbnail at least thumbPx on its shorter side. */
    class Read(val picture: Steering.Picture, val thumb: Bitmap)

    /** Reads u, off the main thread; throws when it is no picture Android decodes, or too large. */
    fun read(context: Context, u: Uri, thumbPx: Int): Read {
        val src = ImageDecoder.createSource(context.contentResolver, u)
        var bmp = ImageDecoder.decodeBitmap(src) { d, info, _ ->
            d.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
            val w = info.size.width
            val h = info.size.height
            val long = max(w, h)
            if (long > MAX_SIDE) d.setTargetSize(w * MAX_SIDE / long, h * MAX_SIDE / long)
        }
        // A JPEG has no transparency: what was clear would turn black.
        if (bmp.hasAlpha()) bmp = onWhite(bmp)
        val out = ByteArrayOutputStream()
        bmp.compress(Bitmap.CompressFormat.JPEG, JPEG_QUALITY, out)
        val bytes = out.toByteArray()
        require(bytes.size <= MAX_BYTES) { "the picture is too large" }
        return Read(Steering.Picture("image/jpeg", bytes), thumb(bmp, thumbPx))
    }

    /** A picture given back from the core (Steering.Taken), as it is, with its thumbnail; off the main thread. */
    fun back(p: Steering.Picture, thumbPx: Int): Read {
        val bmp = ImageDecoder.decodeBitmap(ImageDecoder.createSource(ByteBuffer.wrap(p.data))) { d, _, _ ->
            d.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
        }
        return Read(p, thumb(bmp, thumbPx))
    }

    private fun thumb(bmp: Bitmap, thumbPx: Int): Bitmap {
        val scale = thumbPx.toFloat() / minOf(bmp.width, bmp.height).coerceAtLeast(1)
        return Bitmap.createScaledBitmap(
            bmp,
            (bmp.width * scale).toInt().coerceAtLeast(1),
            (bmp.height * scale).toInt().coerceAtLeast(1),
            true,
        )
    }

    private fun onWhite(bmp: Bitmap): Bitmap {
        val out = Bitmap.createBitmap(bmp.width, bmp.height, Bitmap.Config.ARGB_8888)
        Canvas(out).apply {
            drawColor(Color.WHITE)
            drawBitmap(bmp, 0f, 0f, null)
        }
        return out
    }

    /**
     * Android's photo picker for at most n pictures, or the documents UI
     * where the phone has no photo picker, as AndroidX's
     * PickMultipleVisualMedia chooses (the app has no AndroidX).
     */
    @SuppressLint("InlinedApi")
    fun pick(n: Int): Intent = if (photoPicker()) {
        Intent(MediaStore.ACTION_PICK_IMAGES).apply {
            type = "image/*"
            if (n > 1) putExtra(MediaStore.EXTRA_PICK_IMAGES_MAX, n)
        }
    } else {
        Intent(Intent.ACTION_OPEN_DOCUMENT).apply {
            type = "image/*"
            addCategory(Intent.CATEGORY_OPENABLE)
            putExtra(Intent.EXTRA_ALLOW_MULTIPLE, n > 1)
        }
    }

    // Android 13 has the photo picker, and Android 11 and 12 once Google
    // Play's system updates brought it (SDK extension 2).
    private fun photoPicker(): Boolean = Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU ||
        Build.VERSION.SDK_INT >= Build.VERSION_CODES.R && SdkExtensions.getExtensionVersion(Build.VERSION_CODES.R) >= 2

    /** The pictures a picker returned, in the order picked. */
    fun picked(data: Intent?): List<Uri> {
        val clip = data?.clipData ?: return listOfNotNull(data?.data)
        return (0 until clip.itemCount).mapNotNull { clip.getItemAt(it).uri }
    }
}
