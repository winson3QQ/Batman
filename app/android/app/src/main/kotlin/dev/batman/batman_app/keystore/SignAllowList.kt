package dev.batman.batman_app.keystore

// Design §2: every Keystore key signs only the formats it exists for (proto.go:26-33). Purpose separation only — it
// does not stop an attacker inside the app process (honest boundary, design §2). Kotlin never parses records; this
// check looks only at the bytes it is asked to sign. Remote invites (254-app-member-join §2): the admin key also signs
// invite / member_secrets Sig_structures; the owner key also signs a Sig_structure whose aad is exactly the join
// request label.
object SignAllowList {
    private val OWNER_PREFIXES = listOf("batman-owner-enc-v1", "batman-owner-auth-v1", "batman-owner-op-v1")
        .map { it.toByteArray(Charsets.US_ASCII) }
    // #255 (255-app-switch-design-v3.md §3.5): batman-network-switch-v1 = the second phase of a key change
    private val ADMIN_LABELS = listOf(
        "batman-netcfg-v1", "batman-members-v1", "batman-secrets-v1", "batman-invite-v1", "batman-msecrets-v1", "batman-network-switch-v1",
    )
        .map { it.toByteArray(Charsets.US_ASCII) }
    private val OWNER_SIG_LABEL = "batman-joinreq-v1".toByteArray(Charsets.US_ASCII)
    private val OWNER_ENC_LABEL = "batman-owner-enc-v1".toByteArray(Charsets.US_ASCII)

    private fun startsWith(b: ByteArray, p: ByteArray) = b.size > p.size && b.copyOfRange(0, p.size).contentEquals(p)

    /**
     * The owner key signs only inputs that start with one of its three labels (and carry something after it), or a
     * COSE Sig_structure whose external_aad is exactly batman-joinreq-v1 (a join request).
     */
    fun ownerMaySign(input: ByteArray): Boolean =
        OWNER_PREFIXES.any { startsWith(input, it) } || sigStructureAad(input)?.contentEquals(OWNER_SIG_LABEL) == true

    /**
     * Is [input] sig_enc's input ("batman-owner-enc-v1" ‖ owner_enc_pub)? The owner key then vouches for owner_enc, so the
     * gate needs owner_enc at an allowed level too (KeyOp.BIND_OWNER_ENC). The other owner inputs need no other key:
     * owner-auth = login, owner-op = a verb of a logged-in session (an admin signature it needs is gated on its own),
     * joinreq = a join request, whose sig_enc is signed separately through this same prefix (invite.rs).
     */
    fun bindsOwnerEnc(input: ByteArray): Boolean = startsWith(input, OWNER_ENC_LABEL)

    /** What a sig_enc input binds: the bytes after the label (owner_enc_pub, 65 B, when well formed). */
    fun boundKey(input: ByteArray): ByteArray = input.copyOfRange(OWNER_ENC_LABEL.size, input.size)

    /** The admin key signs only a COSE Sig_structure whose external_aad is exactly one of its labels. */
    fun adminMaySign(tbs: ByteArray): Boolean = sigStructureAad(tbs)?.let { aad -> ADMIN_LABELS.any { it.contentEquals(aad) } } ?: false

    /**
     * The external_aad of a COSE Sig_structure: CBOR array(4) ["Signature1", protected bstr, external_aad bstr, payload
     * bstr], nothing after it. Parsed strictly enough to find the aad; anything else is null (refused).
     */
    fun sigStructureAad(tbs: ByteArray): ByteArray? {
        var i = 0
        fun byte(): Int = if (i < tbs.size) tbs[i++].toInt() and 0xff else -1
        // a definite-length major-type-2/3 head; returns the length, or -1
        fun len(major: Int): Long {
            val h = byte(); if (h < 0 || h shr 5 != major) return -1
            val ai = h and 0x1f
            return when {
                ai < 24 -> ai.toLong()
                ai == 24 -> byte().toLong()
                ai == 25 -> (byte().toLong() shl 8) or byte().toLong()
                ai == 26 -> (0 until 4).fold(0L) { a, _ -> (a shl 8) or byte().toLong() }
                else -> -1
            }
        }
        if (byte() != 0x84) return null
        val ctx = len(3); if (ctx != 10L || i + 10 > tbs.size) return null
        if (!tbs.copyOfRange(i, i + 10).contentEquals("Signature1".toByteArray(Charsets.US_ASCII))) return null
        i += 10
        val prot = len(2); if (prot < 0 || i + prot > tbs.size) return null
        i += prot.toInt()
        val aadLen = len(2); if (aadLen < 0 || i + aadLen > tbs.size) return null
        val aad = tbs.copyOfRange(i, i + aadLen.toInt())
        i += aadLen.toInt()
        val pl = len(2); if (pl < 0 || i + pl != tbs.size.toLong()) return null
        return aad
    }
}
