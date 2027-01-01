import AppKit
import Observation
import SulkyKit
import SwiftUI

/// The views of the main window, the capsule's order (⌘1–⌘4). Board,
/// Git and Activity follow the scope (`AppModel.scope`); the Inbox is
/// never narrowed. Stored by raw value (`mainView`): names only grow.
enum MainView: String, Hashable, CaseIterable {
    case inbox, board, git, activity

    /// The capsule's segment, the menu item and the window's title.
    var title: LocalizedStringResource {
        switch self {
        case .inbox: LocalizedStringResource("Inbox", comment: "View capsule")
        case .board: LocalizedStringResource("Board", comment: "View capsule")
        case .git: LocalizedStringResource("Git", comment: "View capsule")
        case .activity: LocalizedStringResource("Activity", comment: "View capsule")
        }
    }

    /// The view narrows to the scope.
    var narrows: Bool { self != .inbox }
}

/// A view and the project it was narrowed to: what ⌘[ goes back to.
struct ViewScope: Equatable {
    let view: MainView
    let scope: String?
    /// The workspace shown, for a step back from one workspace to another
    /// (`jump(to:)`); nil: Back leaves the selection alone.
    var ref: String? = nil

    /// What the window shows: the Inbox ignores the scope.
    var shown: ViewScope { ViewScope(view: view, scope: view.narrows ? scope : nil) }
}

/// A row of the sidebar.
enum SidebarItem: Hashable {
    /// An inbox entry, by workspace ref (one entry per workspace).
    case entry(String)
    case project(String)
    /// An archived workspace, by its id (refs repeat once a workspace is
    /// archived), in its project's folded group.
    case archived(String, project: String)
    /// A project's “Archived · 7” group head.
    case archivedGroup(String)
    /// A group of projects (its header), by name.
    case group(String)
}

/// The outcome of the last action, shown in the result line.
struct ResultMessage: Equatable, Identifiable {
    let id = UUID()
    let ok: Bool
    let text: String
    /// The workspace it concerns, in `dim` after the statement.
    var ref: String = ""
    /// The part of `text` that is code (a command), drawn in SF Mono.
    var code: String = ""
    /// A hint for the composer (“write the reason below…”): shown in the
    /// session only, gone when the view changes, never in the Board.
    var hint = false
    /// What to do next, as a button in the line (“Open PR”, “Restart
    /// Daemon”).
    var action: ResultAction?
    /// Under way, not done: a hollow ring instead of a dot, never faded.
    var busy = false
    /// A yellow dot: done, with something to know (`show(warning:)`).
    var warns = false

    static func == (a: ResultMessage, b: ResultMessage) -> Bool { a.id == b.id }
}

/// A result line's follow-up.
struct ResultAction {
    let title: LocalizedStringResource
    let perform: @MainActor () -> Void
}

/// The app's state: the board snapshot and inbox from the daemon, the
/// selection, the connection. A pure client: everything shown comes from
/// the API, every change goes through it. On an event the model fetches
/// the snapshot again (coalesced), so it never re-implements the daemon's
/// rules for states, rollups or the inbox order.
@Observable final class AppModel {
    enum Connection: Equatable {
        case connecting
        case connected
        case offline(String)
        /// The daemon speaks another API version.
        case mismatch(daemon: Int, app: Int)
    }

    let settings: AppSettings
    let session: SessionModel

    private(set) var connection: Connection = .connecting {
        didSet {
            if oldValue == .connected, connection != .connected {
                // The copies of the daemon's files go with the connection (board 611).
                remoteFilesStorage?.connectionEnded()
                connectionLost()
            }
        }
    }
    private(set) var version: VersionResult?
    /// `system.check` of an external daemon: its host, OS and owner.
    private(set) var daemonSystem: SystemCheckResult?
    /// `config.editor`: the editor “Open in <editor>” uses and the ones the
    /// daemon found; nil until it arrived (AppModel+Editor).
    var editorConfig: EditorConfig?
    /// The daemon predates `config.editor`: it opens VS Code by the old way.
    var editorLegacy = false
    /// The app's own ssh connection to an external daemon on another
    /// machine; observable itself (its phase, the host key question).
    @ObservationIgnored let tunnel = SSHTunnel()
    /// The daemon's ports forwarded over that connection (AppModel+Ports).
    @ObservationIgnored var remotePorts = RemotePorts()
    /// What `sulky editor argv --remote` says per `[editor] remote` choice
    /// (`auto`, an editor's id): which editor on this Mac opens the files of
    /// a daemon on another machine, or why none does (AppModel+Editor).
    var remoteEditorProbes: [String: RemoteEditorCommand.Outcome] = [:]
    /// Fetching files that live on the daemon's other machine, made on
    /// first use (`remoteFiles`, board 611).
    @ObservationIgnored var remoteFilesStorage: RemoteFileService?
    /// Registers the global hotkey again after Settings › Keyboard changed it.
    @ObservationIgnored var applyHotKey: (() -> Void)?
    /// The board. Replaced only when it changes in more than `rev` and the
    /// sessions' `lastEventSeq` (`differs`), so the seqs in it are stale.
    private(set) var status: StatusResult? {
        didSet { boardIndexStore = nil }
    }
    /// `boardIndex` of the current `status`, built on first use.
    @ObservationIgnored private var boardIndexStore: BoardIndex?
    /// The current board's lookups (`BoardIndex`). Reading it reads
    /// `status`, so a view that uses it follows the board like one that
    /// reads `status`.
    var boardIndex: BoardIndex {
        let rows = status?.rows ?? []
        if let index = boardIndexStore { return index }
        let index = BoardIndex(rows)
        boardIndexStore = index
        return index
    }
    private(set) var inbox: [InboxEntry] = []
    private(set) var harnesses: [HarnessInfo] = []
    /// `workspace.diff` (without patch) of the selected workspace, for the
    /// Branch chip's file lists; `diffRef` names the workspace it belongs to
    /// (`diff(for:)`), so a switch keeps it until the new one arrives.
    private(set) var diff: [RepoDiff] = []
    private(set) var diffRef: String?
    /// The last few workspaces' diffs: switching back shows them at once,
    /// the fetch that follows only updates them.
    @ObservationIgnored private var diffCache: [(ref: String, diff: [RepoDiff])] = []
    /// Something the diff depends on changed for the selected workspace
    /// (`workspace.changed`, `workspace.conflicts`): the next refresh
    /// fetches it.
    @ObservationIgnored private var diffDue = false
    /// Answers of `workspace.diff` arrive in any order (the daemon handles
    /// calls concurrently); an older one must not replace a newer one.
    @ObservationIgnored private var diffOrder = FetchOrder()
    /// `workspace.diff` fetches and coalesced refreshes so far (tests
    /// count them).
    @ObservationIgnored private(set) var diffFetches = 0
    @ObservationIgnored private(set) var refreshes = 0
    /// The toolbar search: filters the inbox and the board by ref and line;
    /// in the Inbox it also searches transcripts (`transcriptSearch`).
    var search = "" {
        didSet { if search != oldValue { transcriptSearch.update(search, client: client) } }
    }
    let transcriptSearch = TranscriptSearch()
    /// A hit the session view cannot show (an earlier session, an archived
    /// workspace): read in a sheet.
    var hitPeek: SearchHit?
    /// Project › Activity's range (toolbar).
    var activityRange: ActivityRange = .hours4
    /// Opens the Usage window (⌘5; set by the app scene).
    var openUsageWindow: (() -> Void)?
    /// Opens sulky › About sulky (set by the app scene).
    var openAboutWindow: (() -> Void)?
    /// The sulky version of a daemon that speaks another API ("0.4.0"),
    /// once asked (`lookUpMismatchedDaemon`); nil otherwise.
    var mismatchedDaemon: String?
    /// The waits when a daemon on another machine went out of reach, for
    /// the summary when it comes back (`ReconnectSummary`).
    @ObservationIgnored var reconnectSummary: ReconnectSummary?
    /// Opens the log window of a daemon on another machine (board 116; set
    /// by the app scene).
    var openLogWindow: (() -> Void)?
    /// The sheet that sets up or updates sulky on the daemon's host (board
    /// 117) and the scene's opener; see AppModel+HostSetup.
    var hostSetup: HostSetupRunner?
    var openHostSetupWindow: (() -> Void)?
    /// A fresher `system.check` of the daemon than the one taken at connect
    /// (Settings › Daemon's push check asks again).
    func noteSystemCheck(_ system: SystemCheckResult) { daemonSystem = system }
    /// The gallery's Activity and Usage data: Activity's answers per
    /// project (a project without one did nothing in the range).
    var stagedActivity: [ProjectActivityResult]?
    var stagedActivityEntries: [String: [Entry]] = [:]
    var stagedUsage: UsageData?
    /// The subscriptions' plan limits as their harnesses last reported them
    /// (`account.usage`: windows, accounts in order with their binding
    /// window, silent harnesses): the sidebar's foot, the menu bar tile,
    /// its menu and the Usage window.
    var planUsage = AccountUsageResult()
    /// `account.usage` came from a daemon without `accounts` and `silent`.
    var planFromOlderDaemon = false
    /// The plan windows alone. The gallery sets them directly, as an older
    /// daemon would send them (no accounts, nobody silent).
    var planWindows: [PlanWindow] {
        get { planUsage.windows }
        set { planUsage = AccountUsageResult(windows: newValue) }
    }
    /// The sidebar's foot (SidebarFoot): today's numbers over
    /// every project (`refreshFoot`), the gallery's in `stagedFoot`.
    var foot: FootUsage?
    var stagedFoot: FootUsage?
    /// Its details asked for (⌃⌘U, the chevron); the main window keeps it
    /// per window (`@SceneStorage`). Below 700 pt of window height they
    /// stay closed (`footFits`).
    var footExpanded = false
    var footFits = true
    /// All caught up without a daemon: the digest since you
    /// left, today's, and what prune would take.
    @ObservationIgnored var stagedCaughtUp: (away: DigestResult, today: DigestResult, prunable: [PruneItem])?
    /// The workspace the Commit sheet (⇧⌘C) and the Push sheet (⇧⌘P) of
    /// the main window act on.
    var commitRef: String?
    var pushRef: String?
    /// The Diff windows' state by workspace ref: comments stay until sent,
    /// also when the window closes.
    private(set) var diffModels: [String: DiffModel] = [:]
    /// The Diff window that is key: its keys (scope `.diff`) act on it.
    var keyDiff: DiffModel?
    /// Opens the Diff window of a workspace (set by the app scene).
    var openDiffWindow: ((String) -> Void)?
    /// The Plan windows' state by workspace ref (`PlanReaderModel`), made
    /// when a window opens and dropped when it closes.
    private(set) var planReaders: [String: PlanReaderModel] = [:]
    /// The Plan window that is key: ⌘O, ⌘R and ⌥⌘⌫ act on it.
    var keyPlan: PlanReaderModel?
    /// Opens the Plan window of a workspace (set by the app scene).
    var openPlanWindow: ((String) -> Void)?
    /// The files sidebar (⌥⌘I): open in the Inbox, and on
    /// the Board (every project or one), where it follows the selected
    /// card and starts closed. The main window keeps both per window
    /// (`@SceneStorage`); `filesSidebarOpen` is the one of the view shown.
    var filesSidebarInbox = false
    var filesSidebarBoard = false
    /// The files browser: tree, preview, ⌘P and ⇧⌘F of the selected workspace.
    @ObservationIgnored private(set) lazy var files = FileBrowserModel(app: self)
    /// The workspace card beside the sidebar's tree rows, and the turns and
    /// agent time it adds to what `status` carries.
    @ObservationIgnored private(set) lazy var workspaceHover = HoverCard(app: self)
    let workspaceUsage = WorkspaceCardUsage()
    /// Lines picked in Files (⌥↩) for the composer to take as a reference
    /// token; the composer rework consumes and clears it.
    var pendingReference: FileReference?
    /// The gallery's file listings (`workspace.files`) by repo path and
    /// folder: shown without a daemon.
    var stagedFiles: [String: [FileEntry]]?
    /// The gallery's Project › Git data.
    var stagedGit: ProjectGitData?
    /// The gallery's Git across every project: each project's
    /// workspaces and forge by project id.
    var stagedGitProjects: [String: ProjectGitData]?

    /// Inbox, Board, Git or Activity; restored on relaunch.
    var view: MainView = .inbox {
        didSet {
            settings.store.set(view.rawValue, forKey: "mainView")
            if view != oldValue, result?.hint == true { result = nil }
            remember(ViewScope(view: oldValue, scope: scope))
        }
    }
    /// The project used to filter Board, Git and Activity (a project id;
    /// nil: All Projects). A project is a scope, not a place: the
    /// sidebar's project rows, the toolbar's pop-up, a Board column's head
    /// and Go › Project set it, Esc and All Projects clear it. The Inbox
    /// ignores it, and opening a workspace leaves it set, so ⌘2 comes back
    /// to the narrowed Board. Per window (`@SceneStorage`).
    var scope: String? {
        didSet { remember(ViewScope(view: view, scope: oldValue)) }
    }
    /// What the window showed before, newest last (⌘[, Go › Back): every
    /// change of view or scope that changes what shows, at most 20.
    var backStack: [ViewScope] = []
    /// Going back or restoring: no step of its own.
    @ObservationIgnored var navigatingQuietly = false
    var selection: SidebarItem? {
        didSet {
            if case .entry(let ref) = selection, ref == treeRef {} else { treeRef = nil }
            plannerRowID = nil
            // New workspace stays through a selection the person did not
            // make (↑↓ in the sidebar, the next row after an answer, n):
            // only `choose` and the other explicit ways end it.
            if renamingRef != nil, selection != oldValue { renamingRef = nil }
            // Any other way of selecting leaves the multi-selection.
            if selection != oldValue, !multi.isEmpty { multi.clear() }
            selectionChanged()
        }
    }
    /// The workspace the detail shows.
    private(set) var selectedRef: String? {
        didSet {
            if let selectedRef {
                files.refsLease.hold("selection", ref: selectedRef)
            } else {
                files.refsLease.release("selection")
            }
        }
    }
    /// All caught up: the first workspace that can be pruned
    /// (⌘⌫ archives it) and what was done today, for the sidebar.
    var caughtUpPrunable: String?
    var doneToday: [DoneItem] = []
    /// What the person hid from Done today, for the day it was hidden.
    var doneTodayHidden = DoneToday.Hidden() {
        didSet { settings.store.set(["day": doneTodayHidden.day, "ids": doneTodayHidden.ids], forKey: "doneTodayHidden") }
    }
    /// One refresh of Done today at a time; one asked for meanwhile runs
    /// after it.
    @ObservationIgnored var doneTodayRunning = false
    @ObservationIgnored var doneTodayDirty = false
    /// The header chips' popovers (HeaderChips): the Agent chip (⌘I, the
    /// old Session Info) and the Subagents chip (`v`, Workspace › Show
    /// Subagents); the context popover (⌃⌘K) of the shown workspace.
    var showAgent = false
    /// The Agent popover opens with its first menu focused.
    var agentFocusesMenu = false
    var showSubagents = false
    /// The Tasks chip's popover (⌃⌘L, Workspace › Show Tasks).
    var showTasks = false
    /// The subagent lane beside the transcript (SubagentLane):
    /// the open subagent, its parents folded to rails, widened or not.
    /// Per workspace: another workspace or a new run closes it.
    var lanes = LaneStack()
    /// The subagent whose lane is open (`lanes.open`).
    var focusedSubagent: String? { lanes.open }
    /// An entry the open lane scrolls to once it has loaded it: a click on
    /// a timeline tick sets it after `focusSubagent`; another
    /// lane drops it.
    var laneScrollTo: Int?
    /// The composer's chip naming the open lane's subagent was removed:
    /// prompts go out without the line about it until another lane opens.
    var laneMentionOff = false
    /// The lane (or one of its rails) has keyboard focus: ⌘↩ widens it
    /// there (scope `.lane`), Esc closes it.
    var laneFocused = false
    /// The subagent whose head on a trail has keyboard focus: ⌘↩ opens its
    /// lane widened (scope `.lane`).
    var focusedHead: String?
    /// The selected row of the Subagents list while it is open: what
    /// Stop Subagent (⇧⌘.) acts on there.
    var subagentListSelection: String?
    var showContext = false
    /// The keyboard overlay (⌘/ or ?).
    var showHelp = false
    /// Uninstall sulky….
    var showUninstall = false
    /// New workspace (⌘N): the composer that creates one, in
    /// the session's place.
    var creating: NewWorkspaceDraft?
    /// The draft left with words in it (Esc, a workspace chosen): the next
    /// ⌘N brings it back; a create or Go There drops it.
    private(set) var parkedDraft: NewWorkspaceDraft?
    /// The workspace whose title is being renamed in the header (K-Q1).
    var renamingRef: String?
    /// New Project… (⇧⌘N).
    var showNewProject = false
    /// The workspace the archive sheet asks about (⌘⌫ on a workspace).
    var archiveRef: String?
    /// The workspaces the Archive N sheet asks about (⌘⌫ on several).
    var archiveMany: [String]?
    /// The planner workspace whose open proposals the Start All N… sheet
    /// lists (the card's button, a proposal row's menu).
    var startAll: String?
    /// The tree's rows selected with ⌘-click and ⇧-click; the
    /// detail shows a placeholder while there are several.
    var multi = RowSelection()
    /// Workspace › Prune….
    var showPrune = false
    /// The workspace row of the sidebar's tree chosen last: it carries the
    /// selection instead of the same workspace's row under Needs you
    /// (ProjectTreeRow README). Any other way of selecting clears it.
    var treeRef: String?
    /// Projects folded in the sidebar's tree, remembered per project.
    var foldedProjects: Set<String> = [] {
        didSet { settings.store.set(Array(foldedProjects).sorted(), forKey: "foldedProjects"); trimMulti() }
    }
    /// Groups folded in the sidebar, remembered per group name (a rename
    /// moves the key). The Board, the pickers and the search ignore it.
    var foldedGroups: Set<String> = [] {
        didSet { settings.store.set(Array(foldedGroups).sorted(), forKey: "foldedGroups"); trimMulti() }
    }
    /// The planners whose group row in Needs you is open (board 216): a
    /// group is folded by default, and the fold is remembered per planner
    /// while the app runs, not saved.
    var openPlanners: Set<String> = []
    /// The planner group row that carries the selection (its row id,
    /// `InboxGroupRow.id`). The detail keeps what it showed: the selection
    /// itself does not move, so while this is set no entry is current.
    /// Any other way of selecting clears it.
    var plannerRowID: String?
    /// The group whose name is open as a field in the sidebar (a new
    /// group, Rename…).
    var renamingGroup: String?
    /// Each project's archived workspaces, newest first: the
    /// first page loads when the project's tree shows, more on “Show 20
    /// more”, again when a workspace leaves or joins the board.
    var archived: [String: ArchivedList] = [:]
    /// Projects whose archived group is unfolded: folded by default,
    /// remembered per project like the projects themselves.
    var archivedOpen: Set<String> = [] {
        didSet { settings.store.set(Array(archivedOpen).sorted(), forKey: "archivedOpen"); trimMulti() }
    }
    @ObservationIgnored var archivedLoading: Set<String> = []
    /// The archived workspace whose history the middle shows,
    /// while an archived row is selected.
    var history: HistoryModel?
    /// Restore…: the sheet's state while it is open.
    var restoring: RestoreModel?
    var purgeCandidate: Workspace?
    /// Purge N Histories…: the archived workspaces its sheet names, while it is open.
    var purgeMany: [Workspace]?
    /// A workspace archived from here: no row selects it again until the
    /// board no longer lists it.
    @ObservationIgnored var justArchived: Set<String> = []
    /// Whether the sidebar's list has focus: ⌘⌫ there acts on its workspace.
    var sidebarFocused = false

    /// Space on the selected project in the focused sidebar folds or
    /// unfolds it. True when the key was that; the sidebar's own
    /// `onKeyPress(.space)` never saw it (the list's scroll view takes
    /// Space), so the key monitor asks here.
    func spaceFoldsSelectedProject() -> Bool {
        guard sidebarFocused, settings.singleKeyShortcuts else { return false }
        // A planner's group row folds like a project.
        if let id = plannerRowID, let g = plannerGroup(id) {
            togglePlanner(g.planner)
            return true
        }
        switch selection {
        case .project(let id)?:
            if foldedProjects.contains(id) { foldedProjects.remove(id) } else { foldedProjects.insert(id) }
        case .group(let name)?:
            toggleGroupFold(name)
        default:
            return false
        }
        return true
    }
    /// Whether the composer's field or the transcript has focus: ⇧⇥ and
    /// ⌥⇧⇥ move through the mode ring there (scope `.composer`), elsewhere
    /// they move between panes.
    var composerFocused = false
    var transcriptFocused = false
    /// The session's transcript is on screen (no file tab, no widened lane
    /// in its place): ⌘↑ and ⌘↓ go to its top and end (scope `.transcript`).
    var transcriptShown = false
    /// Project keys that prefill a start (`project.config`), by project.
    var projectConfigs: [String: ProjectConfig] = [:]
    /// Projects whose `project.config` is on its way (`loadProjectConfig`).
    private var configsLoading: Set<String> = []
    /// What a harness offers (model, mode, effort), from `harness.list`:
    /// the options its newest session was offered, in any project. The
    /// gallery sets them directly.
    var harnessOptions: [String: SessionOptions] = [:]

    /// A model as its harness lists it (“Sonnet 5.5” for `sonnet-5.5`);
    /// nil when the harness does not list it.
    func modelName(harness: String, value: String) -> String? {
        let values = harnessOptions[harness]?.options.first { $0.kind == OptionKind.model }?.values
        return values?.first { $0.value == value && !$0.name.isEmpty }?.name
    }

    /// Every listed model's name by harness and value, for views that
    /// take it from the environment (a dictionary compares; a closure
    /// would invalidate its readers on every update).
    var modelNames: [String: [String: String]] {
        harnessOptions.mapValues { opts in
            let values = opts.options.first { $0.kind == OptionKind.model }?.values ?? []
            return Dictionary(values.filter { !$0.name.isEmpty }.map { ($0.value, $0.name) }, uniquingKeysWith: { a, _ in a })
        }
    }
    var result: ResultMessage?
    /// The answers being given to open questions with choices, by approval
    /// id (board 317): a pick survives switching workspaces and back.
    var questionDrafts: [String: QuestionDraft] = [:]
    /// Bumped by ⇥ on the question card: its Other field takes focus.
    var questionOtherFocus = 0
    /// How a page an MCP server asked for opens (board 319): the browser;
    /// tests put a recorder here and never open one.
    @ObservationIgnored var openPage: (URL) -> Void = { NSWorkspace.shared.open($0) }
    /// The projects with a `project.fetch` in flight: their Fetch buttons
    /// read “Fetching…” and Workspace › Fetch is off meanwhile.
    var fetching: Set<String> = []
    /// The workspaces with a `workspace.pr` in flight (the proposal card's
    /// Open, the row, Peek, z, the Push sheet): every way in shows
    /// “Opening…” and none can start a second request.
    var openingPR = InFlight<String>()
    /// A proposed workspace whose Decline… alert is open (the card's
    /// button, the row's menu, z then e): the card asks for a reason.
    var decliningProposal: String?
    /// Start With Another Agent…: the proposal whose card takes the focus
    /// on its harness pop-up.
    var proposalFocus: String?
    /// A change that needs the person's confirmation (−32010) and how to
    /// resend it with `confirm: true`.
    var pendingConfirm: PendingConfirm?

    // MARK: Triage

    /// The split the sidebar shows (⌃1–⌃4).
    var split: InboxSplit = .all
    /// The inbox row clicked last: a workspace can list a session and a
    /// pull request (`currentEntry`).
    var selectedEntryID: String?
    /// The selected inbox row's frame in the window, where z opens the
    /// SnoozeMenu.
    var selectedRowFrame: CGRect?
    /// What was acknowledged last, at the end of the list until you leave
    /// the inbox (SnoozeMenu README).
    var acknowledgedNote: String?
    /// The note above the sidebar's foot after a quick archive, with Undo
    /// (ArchiveUndoNote); `archiveUndoTask` clears it after 10 s.
    var archiveUndo: QuickArchive.Undo?
    @ObservationIgnored var archiveUndoTask: Task<Void, Never>?
    /// The refs a quick archive is under way for, and the projects whose
    /// landed tail runs: a second press waits for the first.
    var quickArchiving: Set<String> = []
    /// The answered entry whose row is about to leave (`advanceIfLeft`).
    var leaving: LeavingEntry?
    /// The workspace you work in: you opened its review item or sent it a
    /// prompt (`keep(_:)`). Its entry leaves the list without taking the
    /// selection with it.
    var keptRef: String?
    /// Space, ⌘Y: the ask of a row in a panel over the content.
    let peek = PeekModel()
    /// ⌘K, /: the command palette's panel.
    let palette = PaletteController()
    /// An approval you keep giving, offered as a rule (SuggestedRule).
    var ruleOffer: RuleOffer?
    /// Settings' tab, so the palette and Edit Pattern… open a pane.
    var settingsTab: SettingsTab = .projects
    /// A rule to add in Settings › Approvals, prefilled (Edit Pattern…).
    var policyDraft: PolicyDraft?
    /// Opens the Settings window (set by the app scene).
    var openSettings: (() -> Void)?

    private(set) var client: SulkyClient
    /// Posts the daemon's notifications while the app runs.
    let notifier: Notifier
    /// The ambient panel (off by default).
    let ambient = AmbientPanel()
    /// Settings › Projects, made on first use.
    var projectEditor: ProjectEditor {
        if let e = projectEditorStorage { return e }
        let e = ProjectEditor(model: self)
        projectEditorStorage = e
        return e
    }
    @ObservationIgnored private var projectEditorStorage: ProjectEditor?
    /// Brings the main window forward (set by the app scene).
    var openWindow: (() -> Void)?
    private var feedTask: Task<Void, Never>?
    /// The socket the running feed dials.
    @ObservationIgnored private var feedSocket: String?
    /// When the grace period began (`ConnectionGrace`): at each feed start
    /// and when a connection drops. A failed dial within it stays
    /// `.connecting`; the task turns it `.offline` once it ends.
    @ObservationIgnored private var graceStart: Date?
    @ObservationIgnored private var graceTask: Task<Void, Never>?
    @ObservationIgnored private var lastOfflineError = ""
    /// How long a failed dial counts as connecting; the live tests shorten it.
    @ObservationIgnored var offlineGrace: Duration = ConnectionGrace.period
    /// An event that can change the inbox arrived: the next refresh fetches
    /// the inbox again. Set in `handle`, consumed by the refresh task; a
    /// snapshot always fetches it regardless.
    @ObservationIgnored private var inboxDue = false
    /// Who waits for `project.clone_progress` and `project.clone_done`
    /// (`watchClones`).
    @ObservationIgnored var cloneWatchers: [UUID: AsyncStream<CloneUpdate>.Continuation] = [:]
    private var refreshTask: Task<Void, Never>?
    private var resultTask: Task<Void, Never>?

    init(settings: AppSettings, notifier: Notifier = .shared) {
        self.settings = settings
        self.notifier = notifier
        self.client = SulkyClient(socketPath: settings.socketPath)
        self.session = SessionModel()
        self.view = MainView(rawValue: settings.store.string(forKey: "mainView") ?? "") ?? .inbox
        self.foldedProjects = Set(settings.store.object(forKey: "foldedProjects") as? [String] ?? [])
        self.archivedOpen = Set(settings.store.object(forKey: "archivedOpen") as? [String] ?? [])
        self.foldedGroups = Set(settings.store.object(forKey: "foldedGroups") as? [String] ?? [])
        if let kept = settings.store.dictionary(forKey: "doneTodayHidden") {
            self.doneTodayHidden = DoneToday.Hidden(day: kept["day"] as? String ?? "", ids: kept["ids"] as? [String] ?? [])
        }
        session.openTurnDiff = { [weak self] seq in
            if let self, let ref = selectedRef { openDiff(ref: ref, turn: seq) }
        }
        session.openTurnFileDiff = { [weak self] t in
            if let self, let ref = selectedRef { openDiff(ref: ref, turn: t.turn, file: t.file) }
        }
    }

    var socketPath: String { settings.socketPath }

    /// The editor the boards draw: automatic detection on a Mac with VS Code.
    static let stagedEditor = EditorConfig(name: "auto", resolved: EditorInfo(id: "vscode", name: "VS Code", path: "/usr/local/bin/code"), available: true,
                                           found: [EditorInfo(id: "vscode", name: "VS Code", path: "/usr/local/bin/code")])

    /// A model from given data, never connected: the gallery's scenes.
    static func staged(status: StatusResult?, inbox: [InboxEntry], daemon: String = "0.9.0", view: MainView = .inbox,
                       selected: String? = nil, options: SessionOptions? = nil, entries: [Entry] = [], approvals: [Approval] = [], diff: [RepoDiff] = [],
                       history: [Turn] = [], harnesses: [HarnessInfo] = [], connection: Connection = .connected, subagents: [Subagent] = [],
                       editor: EditorConfig? = AppModel.stagedEditor, system: SystemCheckResult? = nil) -> AppModel {
        let m = AppModel(settings: AppSettings(store: MemoryStore()))
        m.status = status
        m.editorConfig = editor
        m.daemonSystem = system
        m.inbox = inbox
        m.harnesses = harnesses
        m.version = VersionResult(api: 1, daemon: daemon)
        m.connection = connection
        m.view = view
        if let ref = selected, let row = status?.rows.first(where: { $0.ref == ref }) {
            m.selectedRef = ref
            m.selectionStaged = .entry(ref)
            m.diff = diff
            m.diffRef = ref
            m.session.stage(row: row, entries: entries, approvals: approvals, options: options, history: history, subagents: subagents)
        }
        return m
    }

    /// An archived workspace's history selected, never loaded (the
    /// gallery's scenes and the unit tests).
    func stageHistory(_ h: HistoryModel) {
        selectionStaged = .archived(h.id, project: h.project)
        forgetSelectedWorkspace()
        history = h
    }

    /// Sets the selection without fetching (the gallery has no daemon).
    private var selectionStaged: SidebarItem? {
        get { selection }
        set { stagingSelection = true; selection = newValue; stagingSelection = false }
    }
    private var stagingSelection = false

    /// Selects a sidebar row from the keyboard: a project row stays a
    /// selection; only a click or ↩ narrows to it.
    func selectQuietly(_ item: SidebarItem) {
        selection = item
    }

    /// `notify.claim` on a new connection.
    nonisolated static func claimNotifications(_ c: SulkyClient) async throws {
        _ = try await c.call(SulkyMethods.notifyClaim)
    }

    // MARK: Connection

    /// Starts (or restarts, after a socket change) the live board feed; for
    /// an external daemon over SSH the tunnel first, and the feed only while
    /// the tunnel is ready (`tunnelChanged`). A tunnel that already runs to
    /// the same host and socket stays; Reconnect starts it afresh.
    func connect() {
        feedTask?.cancel()
        daemonSystem = nil
        // Another daemon may have other editors, or none.
        editorConfig = nil
        editorLegacy = false
        if settings.useExternalDaemon, !settings.sshHost.isEmpty {
            tunnel.onChange = { [weak self] in self?.tunnelChanged() }
            if tunnel.isReady, tunnel.host == settings.sshHost, tunnel.localSocket == settings.socketPath {
                startFeed()
                return
            }
            stopFeed()
            connection = .connecting
            // A failure counts as connecting through the grace, as a dial does.
            graceStart = AppClock.now
            tunnel.connect(host: settings.sshHost, remote: settings.remoteSocket)
            return
        }
        tunnel.stop()
        startFeed()
    }

    /// The Reconnect buttons: over SSH a fresh connection, its retries from
    /// the first step; else the feed again.
    func reconnect() {
        guard settings.useExternalDaemon, !settings.sshHost.isEmpty else { return connect() }
        feedTask?.cancel()
        daemonSystem = nil
        stopFeed()
        tunnel.onChange = { [weak self] in self?.tunnelChanged() }
        tunnel.connect(host: settings.sshHost, remote: settings.remoteSocket)
    }

    /// The tunnel's phase changed: the feed runs only while it is ready.
    private func tunnelChanged() {
        guard settings.useExternalDaemon, !settings.sshHost.isEmpty else { return }
        defer { ambient.update() }
        forwardsFollowTunnel()
        switch tunnel.phase {
        case .ready:
            if feedSocket != settings.socketPath || feedTask == nil { startFeed() }
        case .idle:
            break
        case .connecting:
            // ssh asks about a host key: its sheet is on the main window.
            if tunnel.hostKeyQuestion != nil { openWindow?() }
            stopFeed()
            // A drop keeps the last snapshot dimmed through the grace; an
            // attempt after an offline state keeps saying so.
            if connection == .connected { disconnected(String(localized: "reconnecting over ssh…", comment: "SSH tunnel")) }
        case .waiting(let p, _), .paused(let p):
            stopFeed()
            disconnected(p.line)
        case .needsYou(let p):
            // Waiting would not change it: offline at once.
            stopFeed()
            graceTask?.cancel()
            graceTask = nil
            lastOfflineError = p.line
            connection = .offline(p.line)
        }
    }

    /// Ends the feed and its connection while the tunnel is down.
    private func stopFeed() {
        feedTask?.cancel()
        feedTask = nil
        feedSocket = nil
        files.refsLease.disconnect()
        session.detach()
        let old = client
        Task { await old.close() }
    }

    private func startFeed() {
        feedTask?.cancel()
        let path = settings.socketPath
        feedSocket = path
        files.refsLease.disconnect()
        let old = client
        Task { await old.close() }
        client = SulkyClient(socketPath: path)
        session.attach(client: client, socketPath: path, app: self)
        connection = .connecting
        graceTask?.cancel()
        graceTask = nil
        graceStart = AppClock.now
        // While the app runs it posts the notifications: it claims them on
        // this connection, so the daemon skips Notification Center, and gets
        // them on the topic notify. The claim ends with the connection; the
        // app holds it also when macOS said no, so a no is respected
        // (Notification README).
        let claim = settings.notificationsInApp && notifier.claims
        let topics = claim ? [Topic.notify] : []
        let onConnect: (@Sendable (SulkyClient) async throws -> Void)? = claim ? AppModel.claimNotifications : nil
        let feed = SulkyFeed.board(socketPath: path, extraTopics: topics, onConnect: onConnect)
        feedTask = Task { [weak self] in
            for await update in feed {
                guard let self else { return }
                switch update {
                case .connected(let v):
                    version = v
                    connection = .connected
                    tunnel.noteDaemonAnswered()
                    graceTask?.cancel()
                    graceTask = nil
                    notifier.flush()
                    // Who started the daemon (the menu's daemon line) and, for
                    // an external one, where it runs: beside the feed, which
                    // must not wait for the checks.
                    let c = client
                    Task { [weak self] in
                        let system = try? await c.call(SulkyMethods.systemCheck, SystemCheckParams())
                        self?.daemonSystem = system
                        self?.checkDaemonVersion(system)
                    }
                    if settings.useExternalDaemon { lookUpLocalHost() }
                case .snapshot(let st):
                    apply(st)
                    files.refsLease.connect(to: client)
                    await refreshInbox()
                    summarizeReconnect()
                    // A resync or reconnect may have missed file or ref changes.
                    await refreshDiff()
                    for diff in diffModels.values where files.refsLease.hasHolder(diff.watchHolder) {
                        diff.noteActivity()
                    }
                    // Also after a daemon restart or a first start that
                    // registered the daemon only now.
                    await refreshHarnesses()
                    await refreshPlan()
                    await refreshEditor()
                case .event(let e):
                    handle(e)
                case .disconnected(let error, _):
                    defer { ambient.update() }
                    if case .apiMismatch(let d, let a) = error {
                        if connection != .mismatch(daemon: d, app: a) {
                            mismatchedDaemon = nil
                            lookUpMismatchedDaemon()
                        }
                        connection = .mismatch(daemon: d, app: a)
                    } else {
                        disconnected(error.description)
                    }
                }
            }
        }
    }

    /// A failed dial or a dropped connection: offline at once once the grace
    /// period has passed, else still connecting until it ends. A
    /// drop starts a grace period of its own.
    private func disconnected(_ reason: String) {
        lastOfflineError = reason
        if connection == .connected { graceStart = AppClock.now }
        if case .offline = connection {
            connection = .offline(reason)
            return
        }
        guard let since = graceStart, !ConnectionGrace.showsOffline(since: since, now: AppClock.now, period: offlineGrace) else {
            connection = .offline(reason)
            return
        }
        connection = .connecting
        guard graceTask == nil else { return }
        let left = ConnectionGrace.remaining(since: since, now: AppClock.now, period: offlineGrace)
        graceTask = Task { [weak self] in
            try? await Task.sleep(for: left)
            guard let self, !Task.isCancelled else { return }
            graceTask = nil
            guard connection == .connecting else { return }
            connection = .offline(lastOfflineError)
            ambient.update()
        }
    }

    /// A daemon on another machine went out of reach: what waited then,
    /// for the summary when it is back. Over ssh only: such a daemon
    /// reaches this Mac through the app's claim alone.
    private func connectionLost() {
        guard settings.tunnel, reconnectSummary == nil else { return }
        reconnectSummary = ReconnectSummary(since: AppClock.now, before: Set(needsYou.map(Self.waitKey)))
    }

    /// Back after more than a minute: one notification for what began to
    /// wait meanwhile, "3 waiting on devbox"; nothing when nothing did.
    private func summarizeReconnect() {
        guard let summary = reconnectSummary else { return }
        reconnectSummary = nil
        guard settings.tunnel, let n = summary.waiting(now: needsYou.map(Self.waitKey), at: AppClock.now) else { return }
        notifier.reconnected(host: remoteHost ?? settings.sshHost, waiting: n)
    }

    static func waitKey(_ e: InboxEntry) -> String {
        ReconnectSummary.key(id: e.id, state: e.state, since: e.since)
    }

    /// Stops the feeds and closes the connection (tests).
    func disconnect() {
        feedTask?.cancel()
        feedTask = nil
        graceTask?.cancel()
        graceTask = nil
        planTickTask?.cancel()
        planTickTask = nil
        session.detach()
        files.refsLease.disconnect()
        remoteFilesStorage?.connectionEnded()
        let old = client
        Task { await old.close() }
    }

    private func apply(_ st: StatusResult) {
        let p = Perf.begin("apply"); defer { Perf.end(p) }
        // Every event bumps `rev`: an assignment of the same board would
        // still invalidate every view that reads `status`.
        if Self.differs(st, status) {
            // A workspace left the board (archived) or joined it (restored):
            // the archived groups that are loaded follow.
            let left = Set(st.rows.map(\.workspace.id)) != Set((status?.rows ?? []).map(\.workspace.id))
            if left, !archived.isEmpty {
                Task { await refreshArchived() }
            }
            // Done today follows the workspaces that came and went and the
            // pull requests that merged.
            if status != nil, left || Self.pullRequests(st) != Self.pullRequests(status) {
                Task { await refreshDoneToday() }
            }
            status = st
            trimMulti()
            notifier.registerReplyCategories()
        }
        if !justArchived.isEmpty { justArchived = justArchived.filter { ref in st.rows.contains { $0.ref == ref } } }
        // The history shows: no workspace takes the detail by itself.
        if history != nil { return }
        if selectedRef == nil, let first = st.rows.first(where: { $0.session != nil && !justArchived.contains($0.ref) })
            ?? st.rows.first(where: { !justArchived.contains($0.ref) }) {
            selectedRef = first.ref
            session.show(row: first)
        } else if let ref = selectedRef, let row = st.rows.first(where: { $0.ref == ref }) {
            session.show(row: row)
        }
    }

    private func handle(_ e: Event) {
        // The inbox is fetched again only for an event that can change it
        // (and on a snapshot); every other event leaves it to the next of
        // these or to the next snapshot.
        if Self.inboxEventTypes.contains(e.type) { inboxDue = true }
        // A clone's progress is the sheet's; it must not refresh the board.
        if let clone = CloneUpdate(e) {
            publishClone(clone)
            if case .progress = clone { return }
        }
        switch e.type {
        case EventType.notification:
            if let n = try? e.decodeData(as: SulkyKit.Notification.self) { notifier.post(n) }
            return
        case EventType.accountUsage:
            Task { await refreshPlan() }
            return
        case EventType.workspaceChanged, EventType.workspaceConflicts:
            // The payload is read as a workspace, a string map and, for
            // conflicts, a conflict map. Encode it once and decode each type
            // once with one decoder: the archive check and `concerns` read
            // the workspace, the refs check and `concerns` the string map,
            // and a fresh JSON round trip per read cost the main actor.
            let encoded = try? JSONEncoder().encode(e.data)
            let decoder = JSONDecoder()
            func decode<T: Decodable>(_ type: T.Type) -> T? {
                guard let encoded else { return nil }
                return try? decoder.decode(type, from: encoded)
            }
            let workspace = decode(Workspace.self)
            let strings = decode([String: String].self)
            let conflicts = e.type == EventType.workspaceConflicts ? decode([String: [Conflict]].self) : nil
            if let archivedWorkspace = workspace, archivedWorkspace.archivedAt > 0 {
                Task { await refreshArchived(); await refreshDoneToday() }
            }
            if let ref = selectedRef, Self.concerns(e.type, ref: ref, workspace: workspace, strings: strings, conflicts: conflicts) { diffDue = true }
            // History's lease: a ref of the shown workspace moved.
            if let refs = strings?["refs"] {
                files.gitLog.refsMoved(refs)
                files.timeline.refsMoved(refs)
                if let diff = diffModels[refs], files.refsLease.hasHolder(diff.watchHolder) {
                    diff.noteActivity()
                }
            }
            scheduleRefresh()
        case EventType.sessionStateChanged, EventType.sessionTurn:
            // A turn of the selected workspace started or ended: also one
            // so short that the boards before and after look the same.
            if !e.workspaceId.isEmpty, e.workspaceId == row(for: selectedRef)?.workspace.id { diffDue = true }
            scheduleRefresh()
        default:
            scheduleRefresh()
        }
    }

    /// Event types that can change the inbox: the daemon's `inbox.changed`
    /// (a hold, a wait, a planner, a limit reset, a forge fact, a shell
    /// write) and the events that move a session or a workspace into or out
    /// of an inbox state or change a field an entry shows. The rest leave
    /// the inbox to the next of these or to the next snapshot.
    static let inboxEventTypes: Set<String> = [
        EventType.inboxChanged,
        EventType.sessionStateChanged,
        EventType.sessionSummary,
        EventType.sessionTurn,
        EventType.sessionQueued,
        EventType.approvalOpened,
        EventType.approvalDecided,
        EventType.workspaceChanged,
    ]

    /// Two boards differ in more than their `rev` and their sessions'
    /// `lastEventSeq`. The seq moves with every frame of a running session;
    /// a board that differed in it alone would invalidate every view that
    /// reads `status` several times a second. So `status` keeps the seq of
    /// its last real change: read a session's progress from `turnTools`,
    /// `turnFiles` or `state`, never from `lastEventSeq`.
    static func differs(_ a: StatusResult, _ b: StatusResult?) -> Bool {
        guard let b else { return true }
        return comparable(a) != comparable(b)
    }

    private static func comparable(_ board: StatusResult) -> StatusResult {
        var board = board
        board.rev = 0
        for i in board.rows.indices where board.rows[i].session != nil {
            board.rows[i].session?.lastEventSeq = 0
        }
        return board
    }

    /// Whether a workspace event concerns `ref`: the workspace itself, its
    /// new git facts ({"git": ref}) or its overlaps (keyed by ref). The
    /// caller decodes the payload once and passes the types read here.
    static func concerns(_ type: String, ref: String, workspace: Workspace?, strings: [String: String]?, conflicts: [String: [Conflict]]?) -> Bool {
        if type == EventType.workspaceConflicts {
            return conflicts?[ref] != nil
        }
        if let w = workspace, !w.name.isEmpty { return w.ref == ref }
        return strings?["git"] == ref || strings?["refs"] == ref
    }

    /// Whether the selected workspace's diff may have changed between two
    /// boards: an edit in the running turn (`turnFiles`), a turn that
    /// started or ended (`state`, `turnStartedAt`), a new session, or a git
    /// check. Not `lastEventSeq`: it moves with every frame of a running
    /// session and would fetch the diff on every refresh again.
    static func diffChanged(ref: String?, _ a: StatusResult?, _ b: StatusResult?) -> Bool {
        guard let ref else { return false }
        let x = a?.rows.first { $0.ref == ref }, y = b?.rows.first { $0.ref == ref }
        let oldCheck = x?.gitCheckRevision ?? a?.gitCheckedAt
        let newCheck = y?.gitCheckRevision ?? b?.gitCheckedAt
        if oldCheck != newCheck { return true }
        let sx = x?.session, sy = y?.session
        return x?.workspace.state != y?.workspace.state || sx?.id != sy?.id || sx?.state != sy?.state
            || sx?.turnFiles != sy?.turnFiles || sx?.turnStartedAt != sy?.turnStartedAt
    }

    /// The board's projects in another order or grouping, before the daemon
    /// has answered (`arrange`).
    func showProjects(_ projects: [ProjectSummary]) {
        status?.projects = projects
    }

    /// The board again, now (after a `project.arrange` that failed or
    /// settled).
    func reloadStatus() async {
        if let st = try? await client.call(SulkyMethods.status) { apply(st) }
    }

    /// Fetches status, and the inbox when an event can change it, at most
    /// every 150 ms.
    private func scheduleRefresh() {
        guard refreshTask == nil else { return }
        refreshTask = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(150))
            guard let self else { return }
            refreshTask = nil
            let p = Perf.begin("refresh")
            defer {
                refreshes += 1
                Perf.end(p)
            }
            // The status fetch always runs; the equality checks only skip
            // assigning what did not change. The inbox costs the daemon a
            // board pass, so it runs only when an event can change it. The
            // diff costs ~100 ms of git per call, so it runs only when
            // something it shows may differ.
            let before = status
            if let st = try? await client.call(SulkyMethods.status) { apply(st) }
            if inboxDue {
                inboxDue = false
                await refreshInbox()
            }
            if diffDue || Self.diffChanged(ref: selectedRef, before, status) {
                diffDue = false
                await refreshDiff()
            }
        }
    }

    /// The plan windows again (`account.usage`); an older daemon without
    /// the method leaves them empty.
    func refreshPlan() async {
        if let r = try? await client.call(PlanUsageReply.method) {
            planUsage = r.usage
            planFromOlderDaemon = r.olderDaemon
        } else if await !client.supports(PlanUsageReply.method.name) {
            planFromOlderDaemon = true
        }
        notifier.plan(planWindows)
        if !planWindows.isEmpty, planTickTask == nil {
            planTickTask = Task { [weak self] in
                while !Task.isCancelled {
                    try? await Task.sleep(for: .seconds(60))
                    guard let self else { return }
                    planTick += 1
                    // A reset passes without an event.
                    notifier.plan(planWindows)
                }
            }
        }
    }

    /// Counts minutes while plan windows are known, so the menu bar tile
    /// notices a report growing stale or a reset passing without an event
    /// (a TimelineView in the menu bar label hangs the app).
    private(set) var planTick = 0
    @ObservationIgnored private var planTickTask: Task<Void, Never>?

    /// The plan windows by account, in the daemon's order (UsagePace).
    var planAccounts: [PlanAccount] { PlanAccount.group(planUsage) }
    /// How the sidebar's foot draws them: dense from three accounts.
    var planLayout: PlanAccounts.Layout { PlanAccounts(planUsage, now: AppClock.now).layout }

    /// Since when “While you were away” counts: the app's start, then each
    /// time the inbox emptied.
    private(set) var awaySince = Date()

    /// The whole inbox (`all`): what waits, review items, snoozed entries
    /// marked. Counts take only what needs you (`needsYou`).
    func refreshInbox() async {
        if let r = try? await client.call(SulkyMethods.inboxList, InboxListParams(all: true)) {
            applyInbox(r.entries)
        }
    }

    /// A new inbox from `inbox.list` or the answer of `inbox.snooze` and
    /// `inbox.acknowledge`.
    func applyInbox(_ entries: [InboxEntry]) {
        let p = Perf.begin("applyInbox"); defer { Perf.end(p) }
        let wasWaiting = needsYou
        let nowWaiting = entries.filter(\.needsYou)
        // The last answer: All caught up takes the content, once.
        if !wasWaiting.isEmpty, nowWaiting.isEmpty {
            awaySince = Date()
            // An entry answered elsewhere (TUI, notification) makes way for
            // All caught up. One that left because you looked at it or sent
            // it a prompt keeps its work on screen.
            if case .entry(let ref) = selection, ref != keptRef, wasWaiting.contains(where: { $0.workspace == ref }),
               !entries.contains(where: { $0.workspace == ref && !$0.isSnoozed }) { selection = nil }
            AccessibilityNotification.Announcement(String(localized: "All caught up", comment: "VoiceOver when the inbox empties")).post()
        }
        // Notifications of asks answered or put aside elsewhere leave
        // Notification Center: the session no longer waits, or waits for
        // something else now (a new ask brings its own banner).
        let gone = wasWaiting.filter { old in
            !old.sessionId.isEmpty && !nowWaiting.contains { $0.sessionId == old.sessionId && $0.state == old.state && $0.id == old.id }
        }
        notifier.withdraw(sessions: gone.map(\.sessionId))
        // Animated only when rows come or go: a changed line moves nothing.
        if entries != inbox {
            if Set(entries.map(\.id)) != Set(inbox.map(\.id)) {
                withAnimation(.easeOut(duration: 0.2)) { inbox = entries }
            } else {
                inbox = entries
            }
        }
        if !showsSplits { split = .all }
        advanceIfLeft()
        peek.inboxChanged(self)
        ambient.update()
        // First snapshot: start on the most urgent item.
        if selection == nil, let e = nowWaiting.first { selection = .entry(e.workspace) }
        let badge = nowWaiting.isEmpty ? nil : String(nowWaiting.count)
        if NSApp.dockTile.badgeLabel != badge { NSApp.dockTile.badgeLabel = badge }
    }

    // MARK: Selection

    private func selectionChanged() {
        if stagingSelection { return }
        switch selection {
        case .entry(let ref):
            // A workspace chosen from elsewhere (palette, notification,
            // Board, restoration) shows in the tree when Needs you has no
            // row for it: its project unfolds.
            if ref != selectedRef, entry(for: ref) == nil, let id = row(for: ref)?.project.id, foldedProjects.contains(id) {
                foldedProjects.remove(id)
            }
            select(ref: ref)
        case .project(let id):
            // A project row is the folder (`openFolder`): the detail follows
            // main, else the first workspace.
            if let ref = selectedRefOfProject(id) {
                select(ref: ref)
            } else {
                closeHistory()
            }
        case .archived(let id, let project):
            // From elsewhere (a search hit, an Activity lane) the row shows
            // in its group.
            if foldedProjects.contains(project) { foldedProjects.remove(project) }
            if !archivedOpen.contains(project) { archivedOpen.insert(project) }
            showHistory(id: id, project: project)
        case .archivedGroup, .group, nil:
            break
        }
    }

    /// An archived workspace's history takes the detail: no
    /// workspace is selected meanwhile, so nothing that acts on one (the
    /// composer, Commit, Rename, the session's commands) reaches the
    /// workspace shown before.
    func showHistory(id: String, project: String) {
        if history?.id == id { return }
        forgetSelectedWorkspace()
        let h = HistoryModel(id: id, project: project, app: self)
        history = h
        if !stagingSelection { Task { await h.load() } }
    }

    /// The history makes way for a workspace or a project.
    func closeHistory() {
        guard history != nil else { return }
        history = nil
    }

    /// No workspace shown: the session's feed stops, the files sidebar
    /// and the chips' popovers let go of it.
    func forgetSelectedWorkspace() {
        selectedRef = nil
        session.clear()
        showAgent = false
        showSubagents = false
        showTasks = false
        closeLane()
        focusedHead = nil
        subagentListSelection = nil
    }

    /// A workspace was archived from here: the project's row
    /// takes the selection, and the archived workspace never shows again
    /// from a board that still lists it.
    /// Main's ref is the fresh main's too (`fresh`): it is selected instead,
    /// and no row stays hidden.
    func archivedFromHere(ref: String, project: String, fresh: String = "") {
        clearArchiveUndo()
        // The workspace is gone: its composer leaves the cache and its tasks
        // stop, so nothing keeps polling or editing a workspace that is gone.
        ComposerModel.forget(self, ref: ref)
        if !fresh.isEmpty {
            endCreating()
            selectedEntryID = nil
            selection = .entry(fresh)
            treeRef = fresh
            return
        }
        justArchived.insert(ref)
        // All caught up's prune keeps its view.
        guard selection == .entry(ref) || selectedRef == ref else { return }
        forgetSelectedWorkspace()
        if treeRef == ref { treeRef = nil }
        selection = project.isEmpty ? nil : .project(project)
    }

    func select(ref: String) {
        closeHistory()
        let changed = ref != selectedRef
        if changed { Perf.beginSelect(ref) }
        selectedRef = ref
        if let row = row(for: ref) { session.show(row: row) }
        if changed {
            // The chips' popovers belong to the workspace they opened on.
            showAgent = false
            agentFocusesMenu = false
            showSubagents = false
            showTasks = false
            closeLane()
            focusedHead = nil
            subagentListSelection = nil
            if let project = row(for: ref)?.project.id { loadProjectConfig(project) }
            // The old diff stays until the new one arrives (`diff(for:)`
            // hides it meanwhile); one seen recently shows at once.
            if let cached = diffCache.first(where: { $0.ref == ref }) {
                diff = cached.diff
                diffRef = ref
            }
            Task { await refreshDiff() }
        }
    }

    /// Reads a project's keys once, when one of its workspaces is first
    /// selected: the Run chip needs its `run` script. Edits through the
    /// app store the new config themselves.
    func loadProjectConfig(_ project: String) {
        guard projectConfigs[project] == nil, !configsLoading.contains(project), !stagingSelection else { return }
        configsLoading.insert(project)
        Task {
            if let c = try? await client.call(SulkyMethods.projectConfig, ProjectRef(project: project)), projectConfigs[project] == nil {
                projectConfigs[project] = c
            }
            configsLoading.remove(project)
        }
    }

    /// The diff of a workspace, when the one loaded is its.
    func diff(for ref: String) -> [RepoDiff] { diffRef == ref ? diff : [] }

    /// Whether a `workspace.diff` answer for the workspace has arrived;
    /// until then `diff(for:)` is empty without meaning "no changes".
    func diffLoaded(for ref: String) -> Bool { diffRef == ref }

    func refreshDiff() async {
        guard let ref = selectedRef else { return }
        let p = Perf.begin("refreshDiff"); defer { Perf.end(p) }
        diffFetches += 1
        let ticket = diffOrder.ask()
        if let d = try? await client.call(SulkyMethods.workspaceDiff, WorkspaceDiffParams(workspace: ref)), ref == selectedRef, diffOrder.accept(ticket) {
            if d != diff || diffRef != ref {
                diff = d
                diffRef = ref
            }
            diffCache.removeAll { $0.ref == ref }
            diffCache.insert((ref, d), at: 0)
            if diffCache.count > 5 { diffCache.removeLast() }
        }
    }

    // MARK: Actions

    /// Calls the daemon and reports failures in the result line. A method
    /// the daemon does not know (−32601) means it is older than the app.
    @discardableResult
    func perform<P, R>(_ method: SulkyMethod<P, R>, _ params: P, done: String? = nil) async -> R? {
        do {
            let r = try await client.call(method, params)
            if let done { show(ok: true, done) }
            return r
        } catch {
            report(error)
            return nil
        }
    }

    func report(_ error: Error) {
        let e = SulkyError(error)
        if e.isDaemonOlder {
            // The remedy in the line itself.
            result = ResultMessage(ok: false, text: String(localized: "this needs a newer daemon", comment: "Result line"),
                                   action: settings.useExternalDaemon ? nil
                                       : ResultAction(title: LocalizedStringResource("Restart Daemon", comment: "Result line")) { [weak self] in self?.restartDaemon() })
            resultTask?.cancel()
        } else if case .rpc(let rpc) = e, let text = rpc.errorMessage?.text {
            // The daemon's text in the app's language (internal/msg).
            show(ok: false, text)
        } else {
            show(ok: false, e.description)
        }
    }

    func show(ok: Bool, _ text: String) {
        result = ResultMessage(ok: ok, text: text)
        resultTask?.cancel()
        guard ok else { return }
        scheduleResultClear()
    }

    /// Done, with a warning worth more than the good news: a yellow dot,
    /// gone after 5 s like every result.
    func show(warning text: String) {
        result = ResultMessage(ok: true, text: text, warns: true)
        scheduleResultClear()
    }

    /// What is under way (“fetching shop…”): it stays until the answer
    /// replaces it.
    func showBusy(_ text: String) {
        result = ResultMessage(ok: true, text: text, busy: true)
        resultTask?.cancel()
    }

    /// A hint for the Inbox's composer: it stays until something else
    /// shows or the view changes.
    func showHint(_ text: String) {
        result = ResultMessage(ok: false, text: text, hint: true)
        resultTask?.cancel()
    }

    /// A good result leaves after 5 s.
    func scheduleResultClear() {
        resultTask?.cancel()
        resultTask = Task { [weak self] in
            try? await Task.sleep(for: .seconds(5))
            if !Task.isCancelled { self?.result = nil }
        }
    }

    // MARK: New workspace draft

    /// ⌘N, a Board column's “+”: the composer creates a workspace in
    /// `project` (fixed from a column), else in the selected one's.
    func startCreating(project: String? = nil) {
        // Narrowed, ⌘N and the toolbar's + create in that project.
        guard let id = project ?? narrowedProject?.id ?? selectedProjectID ?? projects.first?.id else { return }
        view = .inbox
        if let d = creating, d.project == id, !d.fixed || project != nil { return }
        // A draft left earlier comes back; its words also go along to
        // another project (references named files of the old one).
        let d: NewWorkspaceDraft
        if let p = parkedDraft ?? creating, p.project == id, p.fixed == (project != nil) {
            d = p
        } else {
            d = NewWorkspaceDraft(project: id, fixed: project != nil, app: self)
            let old = creating ?? parkedDraft
            if let words = old?.composer.plainText, !words.isEmpty { d.composer.setDraft(words) }
            old?.composer.discard()
        }
        parkedDraft = nil
        creating = d
        Task {
            try? await Task.sleep(for: .milliseconds(80))
            d.composer.focus()
        }
    }

    /// Esc, or a workspace chosen: back to what was shown. A draft with
    /// words or references waits for the next ⌘N.
    func endCreating() {
        guard let d = creating else { return }
        creating = nil
        let c = d.composer
        if !c.plainText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || !c.tokens.isEmpty {
            parkedDraft = d
        } else {
            // Dropped: what it uploaded goes too.
            c.discard()
        }
    }

    /// The workspace was created, or Go There took the words along: the
    /// draft is done.
    func finishCreating() {
        creating = nil
        parkedDraft = nil
    }

    // MARK: Sheet and window models

    /// The Diff window's state of a workspace, made on first use.
    @discardableResult
    func diffModel(for ref: String) -> DiffModel {
        if let d = diffModels[ref] { return d }
        let d = DiffModel(ref: ref, app: self)
        diffModels[ref] = d
        return d
    }

    /// The Plan window's state of a workspace, made on first sight.
    @discardableResult
    func planReader(for ref: String) -> PlanReaderModel {
        if let p = planReaders[ref] { return p }
        let p = PlanReaderModel(ref: ref, app: self)
        planReaders[ref] = p
        return p
    }

    /// A Plan window closed: its state goes with it.
    func dropPlanReader(_ ref: String) {
        if keyPlan?.ref == ref { keyPlan = nil }
        planReaders[ref] = nil
    }

    /// The Archive sheet's state of a workspace, made when it opens.
    func archiveModel(for ref: String) -> ArchiveModel {
        if let a = archiveModels[ref] { return a }
        let a = ArchiveModel(model: self, ref: ref)
        archiveModels[ref] = a
        return a
    }

    /// The Commit sheet's state of a workspace, made when it opens.
    func commitModel(for ref: String) -> CommitModel {
        if let c = commitModels[ref] { return c }
        let c = CommitModel(model: self, ref: ref)
        commitModels[ref] = c
        return c
    }

    /// The Commit sheet closed: its state goes with it.
    func dropCommitModel(_ ref: String) { commitModels[ref] = nil }
    @ObservationIgnored private var commitModels: [String: CommitModel] = [:]

    /// The Archive sheet closed: its state goes with it.
    func dropArchiveModel(_ ref: String) { archiveModels[ref] = nil }
    @ObservationIgnored private var archiveModels: [String: ArchiveModel] = [:]

    /// A Diff window closed without comments: its state goes with it.
    func dropDiffModel(_ ref: String) {
        if keyDiff?.ref == ref { keyDiff = nil }
        diffModels[ref] = nil
    }

    // MARK: Harnesses

    /// `harness.list`: once per connection, again after a change to a
    /// harness (Update, a key) and when a harness's options are missing.
    /// The refusal, if the daemon refused.
    @discardableResult func refreshHarnesses() async -> String? {
        do {
            let list = try await client.call(SulkyMethods.harnessList)
            harnesses = list
            harnessOptions = Self.options(of: list)
            return nil
        } catch {
            return SulkyError(error).description
        }
    }

    /// A harness as a call about it returned it (`harness.set_key`,
    /// `.delete_key`).
    func replaceHarness(_ h: HarnessInfo) {
        if let i = harnesses.firstIndex(where: { $0.name == h.name }) { harnesses[i] = h }
    }

    /// The pickers' options per harness. `guarded` says the mode values
    /// carry the harness's ask marks (it has ask modes), so a project that
    /// asks can tell the modes that never ask (`ProjectEditor.neverAsks`).
    static func options(of list: [HarnessInfo]) -> [String: SessionOptions] {
        var out: [String: SessionOptions] = [:]
        for h in list where !h.options.isEmpty {
            let marked = h.options.contains { $0.kind == OptionKind.mode && $0.values.contains(where: \.asks) }
            out[h.name] = SessionOptions(options: h.options, guarded: marked)
        }
        return out
    }

    // MARK: Local host

    /// This Mac's short host name, once `lookUpLocalHost` found it.
    private(set) var localHost: String?
    @ObservationIgnored private var lookingUpHost = false

    /// `ProcessInfo.hostName` resolves the name by reverse DNS and blocks
    /// for half a minute without a resolver answer (35 s at startup, C0):
    /// once per process, on a GCD thread, never from a view body. Not in a
    /// detached task: a cooperative thread held that long is one of only a
    /// few (one per core), and on CI's runner the live tests' lookups, one
    /// per model, starved every other task (Markdown batches never ran).
    private static let shortHostName = Task<String, Never> {
        await withCheckedContinuation { c in
            DispatchQueue.global(qos: .utility).async {
                c.resume(returning: ProcessInfo.processInfo.hostName.split(separator: ".").first.map(String.init) ?? "")
            }
        }
    }

    func lookUpLocalHost() {
        guard localHost == nil, !lookingUpHost else { return }
        // A UI test names another Mac, so that a daemon behind an SSH
        // forward to this one counts as remote.
        if let fake = AppRuntime.hooks.value("SULKY_TEST_LOCAL_HOST") {
            localHost = fake
            return
        }
        lookingUpHost = true
        Task { [weak self] in
            let here = await Self.shortHostName.value
            self?.localHost = here
        }
    }
}

/// A change the daemon refused without `confirm` (−32010).
struct PendingConfirm: Identifiable {
    let id = UUID()
    /// The question as the alert's title; nil: “Confirm”.
    var title: String? = nil
    let message: String
    /// The button that does it; nil: “Continue”.
    var button: String? = nil
    var destructive = true
    /// Why it cannot be done right now: shown, the button disabled.
    var blocked: String? = nil
    /// The window that asked (a Diff window's `confirmOrigin`); nil: the
    /// main window. The alert shows there, whichever window is key.
    var origin: String? = nil
    let resend: () async -> Void
}

extension PendingConfirm {
    /// Leaving an asking mode in a guarded project (−32010):
    /// “Turn off approvals for cart-tax?” with what it means.
    static func approvalsOff(workspace: String, mode: String, project: String, fallback: String, resend: @escaping () async -> Void) -> PendingConfirm {
        let message = mode.isEmpty || project.isEmpty ? fallback
            : String(localized: "In “\(mode)” the agent runs tools without asking, so nothing from this workspace reaches your inbox. The project \(project) asks for approvals.", comment: "Confirm: approvals off")
        return PendingConfirm(title: String(localized: "Turn off approvals for \(workspace)?", comment: "Confirm: approvals off"), message: message,
                              button: String(localized: "Turn Off Approvals", comment: "Confirm: approvals off"), resend: resend)
    }
}

extension PendingConfirm {
    /// A stop that asks less in a guarded project (−32010):
    /// “Stop asking in cart-tax?” with what Edits or Auto lets through.
    static func stopAsking(workspace: String, stop: String, project: String, fallback: String, resend: @escaping () async -> Void) -> PendingConfirm {
        let message: String
        if project.isEmpty {
            message = fallback
        } else if stop == StopID.edits {
            message = String(localized: "In Edits, edits inside the worktree pass without asking; commands, network and paths outside still ask. The project \(project) asks for approvals.",
                             comment: "Confirm: the Edits stop in a project that asks")
        } else {
            message = String(localized: "In Auto nothing asks – only the project's deny rules still hold – so nothing from this workspace reaches your inbox. The project \(project) asks for approvals.",
                             comment: "Confirm: the Auto stop in a project that asks")
        }
        return PendingConfirm(title: String(localized: "Stop asking in \(workspace)?", comment: "Confirm: a stop that asks less in a project that asks"), message: message,
                              button: String(localized: "Switch to \(StopRing.word(stop))", comment: "Confirm: the button that sets a stop which asks less"), resend: resend)
    }
}

/// Something finished today: a workspace whose pull request merged, or
/// one that opened a pull request.
struct DoneItem: Identifiable, Equatable {
    /// What a click opens.
    enum Target: Equatable {
        /// The workspace is on the board.
        case live
        /// It was archived since: its history opens.
        case archived(id: String, project: String)
        /// Archived, and the archive is not found: dim, nothing to open.
        case unresolved
    }

    let id: String
    let ref: String
    let text: String
    var target = Target.live

    var isArchived: Bool { target != .live }
}
