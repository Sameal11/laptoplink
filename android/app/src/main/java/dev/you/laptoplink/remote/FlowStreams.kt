package dev.you.laptoplink.remote

import java.io.InputStream
import java.io.OutputStream
import java.util.concurrent.LinkedBlockingQueue
import kotlinx.coroutines.channels.SendChannel

/** A blocking InputStream that is fed from another thread (the gRPC reply collector). */
class QueueInputStream : InputStream() {
    private val queue = LinkedBlockingQueue<ByteArray>()
    private var current = ByteArray(0)
    private var pos = 0

    fun feed(bytes: ByteArray) {
        queue.put(bytes)
    }

    /** No more data will come; readers get end-of-stream. */
    fun finish() {
        queue.put(EOF)
    }

    override fun read(): Int {
        val one = ByteArray(1)
        return if (read(one, 0, 1) < 0) -1 else one[0].toInt() and 0xFF
    }

    override fun read(b: ByteArray, off: Int, len: Int): Int {
        if (len == 0) return 0
        while (pos >= current.size) {
            val next = queue.take()
            if (next === EOF) {
                queue.put(EOF)
                return -1
            }
            current = next
            pos = 0
        }
        val n = minOf(len, current.size - pos)
        System.arraycopy(current, pos, b, off, n)
        pos += n
        return n
    }

    private companion object {
        val EOF = ByteArray(0)
    }
}

/** An OutputStream that hands every write to a coroutine channel (the gRPC request flow). */
class ChannelOutputStream(private val channel: SendChannel<ByteArray>) : OutputStream() {
    override fun write(b: Int) {
        channel.trySend(byteArrayOf(b.toByte()))
    }

    override fun write(b: ByteArray, off: Int, len: Int) {
        channel.trySend(b.copyOfRange(off, off + len))
    }
}
