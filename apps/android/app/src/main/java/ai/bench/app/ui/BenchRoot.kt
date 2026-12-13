package ai.bench.app.ui

import ai.bench.app.ui.theme.Type
import android.Manifest
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.testTagsAsResourceId
import androidx.lifecycle.ViewModel
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.navigation.NavType
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController
import androidx.navigation.compose.currentBackStackEntryAsState
import androidx.compose.foundation.layout.Column
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ManageSearch
import androidx.compose.material.icons.automirrored.outlined.List
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.Home
import androidx.compose.material.icons.outlined.Bolt
import androidx.compose.material.icons.outlined.Inbox
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material3.Icon
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationBarItemDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp
import androidx.compose.ui.unit.dp
import androidx.navigation.navArgument
import ai.bench.app.BenchApp
import ai.bench.app.MainActivity
import ai.bench.app.data.BenchStore
import ai.bench.app.data.LabStore
import ai.bench.app.ui.session.SessionScreen
import ai.bench.app.ui.session.SessionViewModel
import ai.bench.app.ui.theme.Bench
import ai.bench.app.ui.theme.BenchTheme
import kotlinx.coroutines.flow.MutableStateFlow

@Composable
fun BenchRoot(openSession: MutableStateFlow<String?>) {
    val app = BenchApp.instance
    val theme by app.settings.theme.collectAsState(null)
    val loaded by app.loaded.collectAsState()
    val store by app.store.collectAsState()

    BenchTheme(theme ?: "system") {
        // Test tags read as resource ids, so `uiautomator dump` gives the layout check its bounds.
        Box(Modifier.fillMaxSize().background(Bench.colors.bg).tagsAsIds()) {
            if (!loaded || theme == null) return@Box
            val s = store
            val adding by app.settings.adding.collectAsState()
            if (s == null) PairScreen()
            else if (adding) PairScreen(onCancel = { app.settings.adding.value = false })
            else Signed(s, openSession)
        }
    }
}

@OptIn(androidx.compose.animation.ExperimentalSharedTransitionApi::class)
@Composable
private fun Signed(store: BenchStore, openSession: MutableStateFlow<String?>) {
    val nav = rememberNavController()
    val state by store.state.collectAsState()
    val target by openSession.collectAsState()

    // A token the server no longer knows (revoked on another device) goes back to pairing.
    LaunchedEffect(state.unauthorized) {
        if (state.unauthorized) BenchApp.instance.settings.forget()
    }
    LaunchedEffect(target) {
        target?.let {
            nav.navigate("session/$it") { launchSingleTop = true }
            openSession.value = null
        }
    }

    // Notifications are what tell you Claude is waiting while the phone is in a pocket.
    val askNotifications = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {}
    LaunchedEffect(Unit) {
        if (MainActivity.needsNotificationPermission) askNotifications.launch(Manifest.permission.POST_NOTIFICATIONS)
    }

    val back by nav.currentBackStackEntryAsState()
    val route = back?.destination?.route
    // The lab shell (Design-brief.md, "The lab shell"): no bottom bar. Home's header holds
    // Search and Settings; everything else is reached from Home or from Search.
    val tabs = listOf("lab")
    var newSession by remember { mutableStateOf(false) }
    var addProject by remember { mutableStateOf(false) }
    var newMenu by remember { mutableStateOf(false) }
    var research by remember { mutableStateOf(false) }
    var researchAsk by remember { mutableStateOf("") }
    val askedNew by BenchApp.instance.requestNew.collectAsState()
    LaunchedEffect(askedNew) { if (askedNew) { newSession = true; BenchApp.instance.requestNew.value = false } }
    // Tablets and unfolded foldables: Home stays docked on the left, what you open shows beside it.
    val wide = androidx.compose.ui.platform.LocalConfiguration.current.screenWidthDp >= 700
    val open: (String) -> Unit = {
        nav.navigate("session/$it") { if (wide) popUpTo("lab"); launchSingleTop = true }
    }
    val lab = remember(store.api) { LabStore(store.api) }
    // The composer sheet, raised from Home's pill, a System's pill, or a command.
    var compose by remember { mutableStateOf<Pair<ai.bench.app.ui.lab.ComposeTarget, String>?>(null) }
    val onCompose: (ai.bench.app.ui.lab.ComposeTarget, String) -> Unit = { t, text -> compose = t to text }
    val home: @Composable () -> Unit = {
        ai.bench.app.ui.lab.HomeView(store, lab,
            onUnit = { nav.navigate("unit/$it") },
            onApp = { nav.navigate("app/$it") },
            onOpen = open,
            onProject = { nav.navigate("project/$it") },
            onList = { nav.navigate(when (it) { "automations:notlive" -> "automations?state=NotLive"; "projects" -> "projects"; else -> it }) { launchSingleTop = true } },
            onSearch = { nav.navigate("search") { launchSingleTop = true } },
            onSettings = { nav.navigate("settings") { launchSingleTop = true } },
            onCompose = onCompose)
    }
    // Material 3 Expressive motion: screens move on springs, so they settle rather than stop.
    val move = androidx.compose.animation.core.spring<androidx.compose.ui.unit.IntOffset>(dampingRatio = 0.85f, stiffness = 380f)
    val fade = androidx.compose.animation.core.spring<Float>(stiffness = 500f)

    androidx.compose.animation.SharedTransitionLayout {
    androidx.compose.runtime.CompositionLocalProvider(LocalShared provides this) {
    androidx.compose.foundation.layout.Row(Modifier.fillMaxSize()) {
    if (wide) {
        Box(Modifier.width(380.dp).fillMaxHeight()) {
            home()
        }
        androidx.compose.material3.VerticalDivider(color = Bench.colors.line)
    }
    Column(Modifier.weight(1f).fillMaxHeight()) {
        NavHost(
            nav,
            startDestination = "lab",
            modifier = Modifier.weight(1f),
            enterTransition = { if (initialState.destination.route in tabs && targetState.destination.route in tabs) fadeIn(fade) else slideInHorizontally(move) { it / 3 } + fadeIn(fade) },
            exitTransition = { fadeOut(fade) + androidx.compose.animation.scaleOut(targetScale = 0.96f) },
            popEnterTransition = { fadeIn(fade) + androidx.compose.animation.scaleIn(initialScale = 0.96f) },
            popExitTransition = { slideOutHorizontally(move) { it / 3 } + fadeOut(fade) },
        ) {
            composable("lab") {
                if (wide) EmptyDetail() else androidx.compose.runtime.CompositionLocalProvider(LocalNavScope provides this) { home() }
            }
            composable("needs") {
                ai.bench.app.ui.lab.NeedsView(store, lab, onBack = { nav.popBackStack() }, onUnit = { nav.navigate("unit/$it") }, onOpen = open, onCompose = onCompose)
            }
            composable("apps") {
                ai.bench.app.ui.lab.AppsView(lab, onBack = { nav.popBackStack() }, onApp = { nav.navigate("app/$it") })
            }
            composable("automations?state={state}", arguments = listOf(navArgument("state") { type = NavType.StringType; defaultValue = "" })) { e ->
                ai.bench.app.ui.lab.AutomationsView(lab, e.arguments?.getString("state").orEmpty(), onBack = { nav.popBackStack() }, onUnit = { nav.navigate("unit/$it") })
            }
            composable("unit/{id}?pause={pause}", arguments = listOf(navArgument("id") { type = NavType.StringType },
                navArgument("pause") { type = NavType.BoolType; defaultValue = false })) { e ->
                val id = e.arguments?.getString("id") ?: return@composable
                ai.bench.app.ui.lab.SystemView(store, lab, id, askPause = e.arguments?.getBoolean("pause") == true,
                    onBack = { nav.popBackStack() },
                    onApp = { nav.navigate("app/$it") },
                    onOpen = open,
                    onConversations = { nav.navigate("unit/$id/conversations") },
                    onHistory = { nav.navigate("unit/$id/history") },
                    onNotes = { nav.navigate("unit/$id/notes") },
                    onCost = { nav.navigate("unit/$id/cost") },
                    onCompose = onCompose,
                    onUnit = { nav.navigate("unit/$it") })
            }
            composable("unit/{id}/conversations", arguments = listOf(navArgument("id") { type = NavType.StringType })) { e ->
                val id = e.arguments?.getString("id") ?: return@composable
                ai.bench.app.ui.lab.ConversationsView(store, lab, id, onBack = { nav.popBackStack() }, onOpen = open, onCompose = onCompose)
            }
            composable("unit/{id}/history", arguments = listOf(navArgument("id") { type = NavType.StringType })) { e ->
                ai.bench.app.ui.lab.HistoryView(store, lab, e.arguments?.getString("id") ?: return@composable, onBack = { nav.popBackStack() })
            }
            composable("unit/{id}/notes", arguments = listOf(navArgument("id") { type = NavType.StringType })) { e ->
                ai.bench.app.ui.lab.NotesView(store, lab, e.arguments?.getString("id") ?: return@composable, onBack = { nav.popBackStack() })
            }
            composable("unit/{id}/cost", arguments = listOf(navArgument("id") { type = NavType.StringType })) { e ->
                ai.bench.app.ui.lab.CostView(store, lab, e.arguments?.getString("id") ?: return@composable, onBack = { nav.popBackStack() }, onUnit = { nav.navigate("unit/$it") })
            }
            composable("app/{id}", arguments = listOf(navArgument("id") { type = NavType.StringType })) { e ->
                val id = e.arguments?.getString("id") ?: return@composable
                AppFrameScreen(store, lab, id, onBack = { nav.popBackStack() })
            }
            // The Inbox is gone: anything that still asks for it lands on Home, whose Needs you holds it.
            composable("inbox") {
                LaunchedEffect(Unit) { nav.navigate("lab") { popUpTo("lab") { inclusive = true }; launchSingleTop = true } }
            }
            composable("search?q={q}", arguments = listOf(navArgument("q") { type = NavType.StringType; defaultValue = "" })) { e ->
                SearchScreen(store, lab, initial = e.arguments?.getString("q").orEmpty(), onBack = { nav.popBackStack() },
                    onUnit = { nav.navigate("unit/$it") },
                    onApp = { nav.navigate("app/$it") },
                    onProject = { nav.navigate("project/$it") },
                    onOpen = open,
                    onPlace = { nav.navigate(it) })
            }
            composable("archived") { ArchivedScreen(lab, onBack = { nav.popBackStack() }, onUnit = { nav.navigate("unit/$it") }) }
            composable("home") {
                androidx.compose.runtime.CompositionLocalProvider(LocalNavScope provides this) {
                    HomeScreen(store, onOpen = open, onNew = { newMenu = true }, onSearch = { nav.navigate("sessions") }, onSchedules = { nav.navigate("schedules") }, onSchedule = { nav.navigate("schedule/$it") }, onAbout = { nav.navigate("about") }, onActivity = { nav.navigate("activity") })
                }
            }
            composable("research") {
                ResearchScreen(store, onOpen = open, onResearch = { researchAsk = it; research = true }, onSchedules = { nav.navigate("schedules") }, onSchedule = { nav.navigate("schedule/$it") }, onAbout = { nav.navigate("about") }, onKeep = { store.schedulePrefill = it; nav.navigate("schedule/new") })
            }
            composable("sessions") { SessionsScreen(store, onOpen = open, onBack = { nav.popBackStack() }) }
            composable("projects") { ProjectsScreen(store, onOpen = { nav.navigate("project/$it") }, onAdd = { addProject = true }, onAsk = { nav.navigate("ask") }) }
            composable("ask") { SessionsScreen(store, onOpen = open, onBack = { nav.popBackStack() }, askOnly = true) }
            composable("settings") { SettingsScreen(store, onOpen = { nav.navigate(it) }, onBack = { nav.popBackStack() }) }
            composable("about") { AboutScreen(store, onBack = { nav.popBackStack() }, onOpen = open, onRules = { nav.navigate("rules") }) }
            composable("rules") { RulesScreen(store, onBack = { nav.popBackStack() }) }
            composable("reach") { CanReachScreen(store, onBack = { nav.popBackStack() }, onBrowser = { nav.navigate("browser") }, onDevice = { nav.navigate("device/$it") }, onPhone = { nav.navigate("phone") }) }
            composable("phone") { PhoneScreen(store, onBack = { nav.popBackStack() }) }
            composable("device/{id}", arguments = listOf(navArgument("id") { type = NavType.StringType })) { e ->
                DeviceScreen(store, e.arguments?.getString("id") ?: "", onBack = { nav.popBackStack() })
            }
            composable("browser") { BrowserScreen(store, onBack = { nav.popBackStack() }) }
            composable("housekeeping") { HousekeepingScreen(store, onBack = { nav.popBackStack() }, onArchive = { nav.navigate("archive") }) }
            composable("archive") { ArchiveScreen(store, onBack = { nav.popBackStack() }) }
            composable("activity") { ActivityScreen(store, onBack = { nav.popBackStack() }, onOpen = open) }
            composable("spending") { SpendingScreen(store, onBack = { nav.popBackStack() }) }
            composable("schedules") { SchedulesScreen(store, onBack = { nav.popBackStack() }, onEdit = { nav.navigate("schedule/${it ?: "new"}") }) }
            composable("schedule/{id}", arguments = listOf(navArgument("id") { type = NavType.StringType })) { e ->
                val id = e.arguments?.getString("id")?.takeIf { it != "new" }
                if (id == null) ScheduleScreen(store, null, onBack = { nav.popBackStack() }, onOpen = { nav.popBackStack(); open(it) })
                else SchedulePage(store, id, onBack = { nav.popBackStack() }, onEdit = { nav.navigate("schedule/$id/edit") }, onOpen = open)
            }
            composable("schedule/{id}/edit", arguments = listOf(navArgument("id") { type = NavType.StringType })) { e ->
                ScheduleScreen(store, e.arguments?.getString("id"), onBack = { nav.popBackStack() }, onOpen = { nav.popBackStack(); open(it) })
            }
            composable("devices") { DevicesScreen(store, onBack = { nav.popBackStack() }) }
            composable("workers") { WorkersScreen(store, onBack = { nav.popBackStack() }) }
            composable("dashboard") { DashboardScreen(store, onBack = { nav.popBackStack() }) }
            composable("diagnostics") { DiagnosticsScreen(store, onBack = { nav.popBackStack() }) }
            composable("notifications") { NotificationsScreen(onBack = { nav.popBackStack() }) }
            composable("limit") { UsageLimitScreen(store, onBack = { nav.popBackStack() }) }
            composable("subagents/{scope}", arguments = listOf(navArgument("scope") { type = NavType.StringType })) { e ->
                SubagentsScreen(store, e.arguments?.getString("scope") ?: "default", onBack = { nav.popBackStack() })
            }
            composable("session/{id}", arguments = listOf(navArgument("id") { type = NavType.StringType })) { entry ->
                val id = entry.arguments?.getString("id") ?: return@composable
                val vm: SessionViewModel = viewModel(key = "session-$id", factory = factory { SessionViewModel(id, store) })
                androidx.compose.runtime.CompositionLocalProvider(LocalNavScope provides this) {
                SessionScreen(vm, onBack = { nav.popBackStack() }, onTask = { nav.navigate("task/$it") }, onTerminal = { nav.navigate("terminal/$id") }, onResume = { nav.navigate("shell/claude/$id") },
                    onKeepWatching = { store.schedulePrefill = it; nav.navigate("schedule/new") }, onOpen = { nav.popBackStack(); open(it) },
                    systemName = { unitId -> lab.find(unitId)?.name })
                }
            }
            composable("terminal/{id}", arguments = listOf(navArgument("id") { type = NavType.StringType })) { entry ->
                val id = entry.arguments?.getString("id") ?: return@composable
                val ses = store.state.value.sessions.firstOrNull { it.id == id }
                TerminalScreen(store.api, "session=${java.net.URLEncoder.encode(id, "UTF-8")}&shell=1", ses?.title ?: "Session", ses?.cwd?.replace(Regex("^/(home|Users)/[^/]+"), "~") ?: "", onBack = { nav.popBackStack() })
            }
            composable("task/{id}", arguments = listOf(navArgument("id") { type = NavType.StringType })) { entry ->
                val id = entry.arguments?.getString("id") ?: return@composable
                TaskScreen(store, id, onBack = { nav.popBackStack() }, onOpen = open,
                    onTerminal = { nav.navigate("shell/task/$id") }, onSubagents = { nav.navigate("subagents/task:$id") })
            }
            composable("project/{id}", arguments = listOf(navArgument("id") { type = NavType.StringType })) { entry ->
                val id = entry.arguments?.getString("id") ?: return@composable
                ProjectScreen(store, id, onBack = { nav.popBackStack() }, onOpen = open, onTask = { nav.navigate("task/$it") },
                    onTerminal = { nav.navigate("shell/project/$id") }, onSubagents = { nav.navigate("subagents/project:$id") },
                    lab = lab, onUnit = { nav.navigate("unit/$it") })
            }
            composable("shell/{kind}/{id}", arguments = listOf(navArgument("kind") { type = NavType.StringType }, navArgument("id") { type = NavType.StringType })) { e ->
                val kind = e.arguments?.getString("kind") ?: return@composable
                val id = e.arguments?.getString("id") ?: return@composable
                val st = store.state.value
                if (kind == "claude") {
                    val ses = st.sessions.firstOrNull { it.id == id }
                    TerminalScreen(store.api, "session=${java.net.URLEncoder.encode(id, "UTF-8")}", ses?.title ?: "Session", "claude --resume", onBack = { nav.popBackStack() })
                    return@composable
                }
                val (title, place) = if (kind == "task") st.tasks.firstOrNull { it.id == id }.let { (it?.title ?: "Task") to (it?.branch ?: "") }
                    else st.projects.firstOrNull { it.id == id }.let { (it?.name ?: "Project") to (it?.path?.replace(Regex("^/(home|Users)/[^/]+"), "~") ?: "") }
                TerminalScreen(store.api, "$kind=${java.net.URLEncoder.encode(id, "UTF-8")}", title, place, onBack = { nav.popBackStack() })
            }
        }
    }
    }
    }
    }

    compose?.let { (target, text) ->
        ai.bench.app.ui.lab.ComposerSheet(store, lab, target, text,
            onDismiss = { compose = null },
            onOpen = open,
            onApp = { nav.navigate("app/$it") },
            onPause = { nav.navigate("unit/$it?pause=true") },
            onSearch = { q -> nav.navigate("search?q=" + java.net.URLEncoder.encode(q, "UTF-8")) },
            onSettings = { nav.navigate("settings") { launchSingleTop = true } })
    }
    val recipes by store.recipes.collectAsState()
    var recipe by remember { mutableStateOf<ai.bench.app.data.Recipe?>(null) }
    if (newMenu) NewMenu(onDismiss = { newMenu = false }, recipes = recipes, onRecipe = { newMenu = false; recipe = it }) { pick ->
        newMenu = false
        when (pick) {
            "session" -> newSession = true
            "research" -> { researchAsk = ""; research = true }
            "schedule" -> nav.navigate("schedule/new")
            "project" -> addProject = true
        }
    }
    recipe?.let { r -> RunRecipeSheet(store, r, onDismiss = { recipe = null }) { recipe = null; open(it) } }
    if (newSession) NewSessionSheet(store, onDismiss = { newSession = false }, onCreated = { newSession = false; open(it) }, onSchedule = { newSession = false; store.schedulePrefill = it; nav.navigate("schedule/new") })
    if (research) NewSessionSheet(store, onDismiss = { research = false }, onCreated = { research = false; open(it) }, research = true, initial = researchAsk)
    // The hidden screen, live, when a notification or an approval asks to watch it.
    val watching by BenchApp.instance.requestWatch.collectAsState()
    if (watching) androidx.compose.ui.window.Dialog(
        onDismissRequest = { BenchApp.instance.requestWatch.value = false },
        properties = androidx.compose.ui.window.DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false),
    ) { PhoneWatch(store) { BenchApp.instance.requestWatch.value = false } }
    // What a session asks this phone to share, decided here.
    val phoneAsks by ai.bench.app.phone.PhoneLink.asks.collectAsState()
    var laterAsks by remember { mutableStateOf(setOf<String>()) }
    // Swiped away: it waits in its notification instead.
    phoneAsks.firstOrNull { it.id !in laterAsks }?.let { a -> PhoneAskSheet(store, a) { laterAsks = laterAsks + a.id } }
    if (addProject) AddProjectSheet(store, onDismiss = { addProject = false }, onAdded = { addProject = false; nav.navigate("project/$it") })
}

@OptIn(androidx.compose.ui.ExperimentalComposeUiApi::class)
private fun Modifier.tagsAsIds(): Modifier = this.then(Modifier.semantics { testTagsAsResourceId = true })

/** Shared-element plumbing: set inside the layout and each screen's transition. */
@OptIn(androidx.compose.animation.ExperimentalSharedTransitionApi::class)
val LocalShared = androidx.compose.runtime.staticCompositionLocalOf<androidx.compose.animation.SharedTransitionScope?> { null } // ui-lint: allow token-locals the shared-transition scope, not a palette
val LocalNavScope = androidx.compose.runtime.staticCompositionLocalOf<androidx.compose.animation.AnimatedVisibilityScope?> { null } // ui-lint: allow token-locals the navigation animation scope, not a palette

/** A session's title travels from its row into the session's header and back. */
@OptIn(androidx.compose.animation.ExperimentalSharedTransitionApi::class)
@Composable
fun Modifier.sharedTitle(key: String?): Modifier {
    val shared = LocalShared.current ?: return this
    val scope = LocalNavScope.current ?: return this
    if (key == null) return this
    return with(shared) { this@sharedTitle.sharedBounds(rememberSharedContentState("title-$key"), scope, resizeMode = androidx.compose.animation.SharedTransitionScope.ResizeMode.ScaleToBounds()) }
}

/** The right pane on a wide screen before anything is open. */
@Composable
private fun EmptyDetail() {
    Box(Modifier.fillMaxSize(), contentAlignment = androidx.compose.ui.Alignment.Center) {
        Text("Open an automation or an app on the left.", color = Bench.colors.muted, fontSize = ai.bench.app.ui.theme.Type.md)
    }
}

@Suppress("UNCHECKED_CAST")
private fun <T : ViewModel> factory(make: () -> T) = object : ViewModelProvider.Factory {
    override fun <V : ViewModel> create(modelClass: Class<V>): V = make() as V
}
