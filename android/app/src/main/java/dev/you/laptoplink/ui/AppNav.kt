package dev.you.laptoplink.ui

import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationBarItemDefaults
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.navigation.NavGraph.Companion.findStartDestination
import androidx.navigation.NavHostController
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.currentBackStackEntryAsState
import androidx.navigation.compose.rememberNavController
import dev.you.laptoplink.files.FilesScreen
import dev.you.laptoplink.media.MediaScreen
import dev.you.laptoplink.pairing.PairScreen
import dev.you.laptoplink.plugins.ControlsScreen
import dev.you.laptoplink.remote.DesktopScreen
import dev.you.laptoplink.remote.RemoteScreen
import dev.you.laptoplink.remote.TerminalScreen

object Routes {
    const val HOME = "home"
    const val MEDIA = "media"
    const val FILES = "files"
    const val REMOTE = "remote"
    const val MORE = "more"
    const val PAIR = "pair"
    const val CONTROLS = "controls"
    const val DESKTOP = "desktop"
    const val TERMINAL = "terminal"
    const val SETTINGS = "settings"
}

private data class Tab(val route: String, val label: String, val glyph: Glyph)

private val tabs = listOf(
    Tab(Routes.HOME, "Home", Glyph.Home),
    Tab(Routes.MEDIA, "Media", Glyph.Media),
    Tab(Routes.FILES, "Files", Glyph.Files),
    Tab(Routes.REMOTE, "Remote", Glyph.Remote),
    Tab(Routes.MORE, "Settings", Glyph.More),
)

private fun NavHostController.goTab(route: String) = navigate(route) {
    popUpTo(graph.findStartDestination().id) { saveState = true }
    launchSingleTop = true
    restoreState = true
}

@Composable
fun AppNav() {
    val nav = rememberNavController()
    val entry by nav.currentBackStackEntryAsState()
    val current = entry?.destination?.route
    val showBar = current == null || tabs.any { it.route == current }
    val toHome = { nav.goTab(Routes.HOME) }

    Scaffold(
        containerColor = MaterialTheme.colorScheme.background,
        contentWindowInsets = WindowInsets(0, 0, 0, 0),
        bottomBar = {
            if (showBar) {
                NavigationBar(containerColor = MaterialTheme.colorScheme.surfaceContainer, tonalElevation = 0.dp) {
                    tabs.forEach { t ->
                        val selected = current == t.route
                        NavigationBarItem(
                            selected = selected,
                            onClick = { nav.goTab(t.route) },
                            icon = {
                                GlyphIcon(
                                    t.glyph,
                                    if (selected) MaterialTheme.colorScheme.onSecondaryContainer else MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            },
                            label = { Text(t.label, style = MaterialTheme.typography.labelMedium) },
                            colors = NavigationBarItemDefaults.colors(
                                indicatorColor = MaterialTheme.colorScheme.secondaryContainer,
                                selectedTextColor = MaterialTheme.colorScheme.onBackground,
                                unselectedTextColor = MaterialTheme.colorScheme.onSurfaceVariant,
                            ),
                        )
                    }
                }
            }
        },
    ) { outer ->
        NavHost(navController = nav, startDestination = Routes.HOME, modifier = Modifier.padding(outer).then(if (showBar) Modifier else Modifier.navigationBarsPadding())) {
            composable(Routes.HOME) { HomeScreen(onPair = { nav.navigate(Routes.PAIR) }, onControls = { nav.navigate(Routes.CONTROLS) }) }
            composable(Routes.MEDIA) { MediaScreen() }
            composable(Routes.FILES) { FilesScreen(onBack = { toHome() }) }
            composable(Routes.REMOTE) {
                RemoteScreen(
                    onBack = { toHome() },
                    onDesktop = { nav.navigate(Routes.DESKTOP) },
                    onTerminal = { nav.navigate(Routes.TERMINAL) },
                )
            }
            composable(Routes.MORE) {
                SettingsScreen(
                    onBack = null,
                    onForgotten = { nav.popBackStack(Routes.HOME, inclusive = false) },
                    onRepair = { nav.navigate(Routes.PAIR) },
                )
            }
            composable(Routes.PAIR) {
                PairScreen(
                    onBack = { nav.popBackStack() },
                    onPaired = { nav.popBackStack(Routes.HOME, inclusive = false) },
                )
            }
            composable(Routes.DESKTOP) { DesktopScreen(onBack = { nav.popBackStack() }) }
            composable(Routes.TERMINAL) { TerminalScreen(onBack = { nav.popBackStack() }) }
            composable(Routes.CONTROLS) { ControlsScreen(onBack = { nav.popBackStack() }) }
        }
    }
}