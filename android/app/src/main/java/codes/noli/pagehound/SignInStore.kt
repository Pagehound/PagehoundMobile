package codes.noli.pagehound

import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyPermanentlyInvalidatedException
import android.security.keystore.KeyProperties
import android.util.AtomicFile
import java.io.File
import java.security.KeyStore
import javax.crypto.AEADBadTagException
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import mobile.LoginVault

/** Called serially by Sessions on a worker thread. Only ciphertext and
 * the provider-generated 12-byte nonce live in the app's no-backup folder. */
internal class SignInStore(directory: String) : LoginVault {
    private val file = AtomicFile(File(directory, "pagehound-login"))
    private val alias = "codes.noli.pagehound.login"
    private val keys get() = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
    private fun key() = keys.getKey(alias, null) as SecretKey?

    private fun create() =
        KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").run {
            init(
                KeyGenParameterSpec.Builder(
                    alias, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT
                )
                    .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                    .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                    .setKeySize(256)
                    .build()
            )
            generateKey()
        }

    private fun discard(): String {
        file.delete()
        keys.deleteEntry(alias)
        return ""
    }

    override fun loadLogin(): String {
        if (!file.baseFile.exists()) return ""
        val bytes = file.readFully()
        if (bytes.size < 28) return discard()
        return try {
            val key = key() ?: return discard()
            val cipher = Cipher.getInstance("AES/GCM/NoPadding")
            cipher.init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(128, bytes, 0, 12))
            cipher.doFinal(bytes, 12, bytes.size - 12).decodeToString()
        } catch (_: KeyPermanentlyInvalidatedException) {
            discard()
        } catch (_: AEADBadTagException) {
            discard()
        }
    }

    override fun storeLogin(record: String): Boolean =
        try {
            if (record.isEmpty()) {
                file.delete()
                if (file.baseFile.exists()) keys.deleteEntry(alias)
                !file.baseFile.exists() || !keys.containsAlias(alias)
            } else {
                val cipher = Cipher.getInstance("AES/GCM/NoPadding")
                cipher.init(Cipher.ENCRYPT_MODE, key() ?: create())
                check(cipher.iv.size == 12)
                val bytes = cipher.iv + cipher.doFinal(record.encodeToByteArray())
                val stream = file.startWrite()
                try {
                    stream.write(bytes)
                    file.finishWrite(stream)
                } catch (e: Exception) {
                    file.failWrite(stream)
                    throw e
                }
                file.readFully().contentEquals(bytes)
            }
        } catch (_: Exception) {
            false
        }

    override fun refreshActivity(active: Boolean) = Unit
}
