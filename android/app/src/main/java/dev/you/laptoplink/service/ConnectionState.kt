package dev.you.laptoplink.service

import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/** What the background link to the agent is doing. */
sealed interface Link {
    data object NotPaired : Link
    data object Connecting : Link
    data class Connected(val hostname: String) : Link
    data class Disconnected(val reason: String, val retryInSeconds: Int) : Link
    /** The agent answered UNAUTHENTICATED: revoked or unknown. Reconnecting is pointless until re-paired. */
    data object Revoked : Link
}

/** Process-wide singleton the UI observes. */
object ConnectionState {
    private val _state = MutableStateFlow<Link>(Link.NotPaired)
    val state: StateFlow<Link> = _state.asStateFlow()

    fun set(link: Link) {
        _state.value = link
    }
}

/** Set by MainActivity while it is visible, so the service can start the unlock screen directly. */
object AppForeground {
    private val visible = AtomicBoolean(false)
    fun setVisible(v: Boolean) = visible.set(v)
    fun isVisible(): Boolean = visible.get()
}
