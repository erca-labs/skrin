import SwiftUI

/// The Folders window: every folder in Skrin, each with a switch that decides if it's kept on this Mac.
/// Like the menu, it uses standard controls and leaves the background to macOS.
struct ManageVolumesView: View {
    @ObservedObject var controller: AgentController
    @Environment(\.controlActiveState) private var activeState

    @State private var newFolder: NewFolder?
    @State private var pendingTrash: AgentFolder?
    @State private var pendingStop: AgentFolder?
    @State private var pendingMerge: PendingMerge?
    /// What a folder's switch is being changed to, so it doesn't flick back while the agent answers.
    @State private var changing: [Int64: Bool] = [:]

    private struct PendingMerge {
        let folder: AgentFolder
        let path: String
        let itemCount: Int
    }

    var body: some View {
        VStack(spacing: 0) {
            if let error = controller.activeErrorMessage {
                SkrinAlertBanner(message: error) {
                    controller.dismissError()
                }
                .padding(.horizontal, 20)
                .padding(.top, 12)
            }

            content
        }
        .frame(minWidth: 440, minHeight: 300)
        .navigationTitle("Folders")
        .sheet(item: $newFolder) { folder in
            AddFolderSheet(controller: controller, path: folder.path)
        }
        .sheet(item: $pendingTrash) { folder in
            TrashFolderSheet(controller: controller, folder: folder)
        }
        .sheet(item: $controller.problemsFolder) { folder in
            FolderProblemsSheet(controller: controller, opened: folder)
        }
        .alert(
            Text("Stop syncing “\(pendingStop?.name ?? "")” on this Mac?"),
            isPresented: isPresented($pendingStop),
            presenting: pendingStop
        ) { folder in
            Button("Stop Syncing") {
                change(folder, to: false) {
                    _ = await controller.unmapVolume(id: folder.id)
                }
            }
            Button("Cancel", role: .cancel) {}
        } message: { _ in
            Text("The files stay on this Mac and in Skrin, but changes no longer sync between them.")
        }
        .alert(
            Text("Merge existing files into “\(pendingMerge?.folder.name ?? "")”?"),
            isPresented: isPresented($pendingMerge),
            presenting: pendingMerge
        ) { merge in
            Button("Merge and Sync") {
                change(merge.folder, to: true) {
                    _ = await controller.mapVolume(id: merge.folder.id, path: merge.path)
                }
            }
            Button("Cancel", role: .cancel) {}
        } message: { merge in
            Text(
                "“\(SkrinFormat.shortPath(merge.path))” already contains \(merge.itemCount) \(merge.itemCount == 1 ? "item" : "items"). "
                    + "Skrin merges them with the folder on the server, and keeps both copies if two files differ."
            )
        }
        .tint(SkrinTheme.primary)
        .onChange(of: activeState) { state in
            if state == .key {
                Task { await controller.refreshStatus() }
            }
        }
        .task {
            await controller.refreshStatus()
        }
    }

    // MARK: Content

    @ViewBuilder
    private var content: some View {
        if let status = controller.status {
            if let folders = status.folders, !folders.isEmpty {
                folderList(folders, serverHost: status.serverHost)
            } else {
                VStack(spacing: 16) {
                    message("No folders yet", detail: "Add a folder from this Mac, or make one in Skrin.")
                    addButton
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        } else if controller.isPaired {
            VStack(spacing: 12) {
                ProgressView()
                    .controlSize(.small)
                Text("Starting sync on this Mac")
                Button("Retry") {
                    Task { await controller.bootstrap() }
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else {
            message("This Mac isn’t paired yet", detail: "Click Skrin in the menu bar to connect it to your server.")
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    private func folderList(_ folders: [AgentFolder], serverHost: String) -> some View {
        Form {
            Section {
                ForEach(folders) { folder in
                    FolderRow(
                        folder: folder,
                        controller: controller,
                        isOn: isKeptHere(folder),
                        onChangeLocation: { chooseLocation(for: folder) },
                        onTrash: {
                            controller.errorMessage = nil
                            pendingTrash = folder
                        }
                    )
                }
            } header: {
                HStack(spacing: 6) {
                    SkrinStatusDot(state: controller.overallSyncState)
                    Text(controller.summaryLabel)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .monospacedDigit()
                }
            } footer: {
                // Right below the list it adds to, as in System Settings.
                HStack(alignment: .top, spacing: 16) {
                    Text("Folders that are switched on are kept on this Mac, and stay in sync with \(serverHost).")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    addButton
                        .fixedSize()
                }
                .padding(.top, 4)
            }
        }
        .formStyle(.grouped)
    }

    private func message(_ title: String, detail: String) -> some View {
        VStack(spacing: 4) {
            Image(systemName: "folder")
                .font(.system(size: 32))
                .foregroundStyle(.secondary)
                .padding(.bottom, 6)
                .accessibilityHidden(true)
            Text(title)
                .font(.headline)
            Text(detail)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
        }
        .padding(.horizontal, 24)
    }

    private var addButton: some View {
        Button("Add Folder…") {
            addFolder()
        }
        .help("Add a folder from this Mac to Skrin")
        .disabled(controller.isBusy)
    }

    // MARK: Actions

    /// The switch shows what was asked for until it's done or cancelled, then what the agent says.
    private func isKeptHere(_ folder: AgentFolder) -> Binding<Bool> {
        Binding(
            get: {
                if let value = changing[folder.id] {
                    return value
                }
                if pendingStop?.id == folder.id {
                    return false
                }
                if pendingMerge?.folder.id == folder.id {
                    return true
                }
                return folder.isSynced
            },
            set: { keep in
                if keep {
                    changing[folder.id] = true
                    // Once the switch is done with the click, since the panel takes over until it's closed.
                    RunLoop.main.perform {
                        MainActor.assumeIsolated {
                            chooseLocation(for: folder)
                        }
                    }
                } else {
                    controller.errorMessage = nil
                    pendingStop = folder
                }
            }
        )
    }

    private func change(_ folder: AgentFolder, to keep: Bool, action: @escaping @MainActor () async -> Void) {
        changing[folder.id] = keep
        Task { @MainActor in
            await action()
            changing[folder.id] = nil
        }
    }

    private func chooseLocation(for folder: AgentFolder) {
        guard let picked = controller.chooseFolder(
            prompt: "Choose where to keep “\(folder.name)” on this Mac",
            initialPath: folder.isSynced ? folder.path : nil
        ) else {
            changing[folder.id] = nil
            return
        }
        change(folder, to: true) {
            do {
                let info = try await controller.inspectFolder(path: picked)
                if info.nonEmpty {
                    pendingMerge = PendingMerge(folder: folder, path: info.path, itemCount: info.itemCount)
                } else {
                    _ = await controller.mapVolume(id: folder.id, path: info.path)
                }
            } catch {
                controller.errorMessage = error.localizedDescription
            }
        }
    }

    private func addFolder() {
        guard let picked = controller.chooseFolder(prompt: "Choose a folder to add to Skrin") else { return }
        controller.errorMessage = nil
        newFolder = NewFolder(path: picked)
    }

    private func isPresented<Item>(_ item: Binding<Item?>) -> Binding<Bool> {
        Binding(
            get: { item.wrappedValue != nil },
            set: { shown in
                if !shown {
                    item.wrappedValue = nil
                }
            }
        )
    }
}

private struct FolderRow: View {
    let folder: AgentFolder
    @ObservedObject var controller: AgentController
    @Binding var isOn: Bool
    let onChangeLocation: () -> Void
    let onTrash: () -> Void

    var body: some View {
        HStack(spacing: 10) {
            Image(nsImage: folder.icon)
                .resizable()
                .frame(width: 28, height: 28)
                .opacity(folder.isSynced ? 1 : 0.5)
                .accessibilityHidden(true)

            VStack(alignment: .leading, spacing: 1) {
                Text(folder.name)
                    .lineLimit(1)
                Text(detail)
                    .font(.subheadline)
                    .foregroundStyle(folder.hasError ? AnyShapeStyle(SkrinTheme.downText) : AnyShapeStyle(.secondary))
                    .monospacedDigit()
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
            .help(folder.path)

            Spacer(minLength: 8)

            SkrinFolderAccessory(folder: folder)

            if folder.isSynced && folder.hasError {
                Button("Details…") {
                    controller.errorMessage = nil
                    controller.problemsFolder = folder
                }
                .controlSize(.small)
                .accessibilityLabel("See what’s wrong with \(folder.name)")
            }

            Menu {
                actions
            } label: {
                Image(systemName: "ellipsis")
                    .foregroundStyle(.secondary)
                    .accessibilityLabel("More for \(folder.name)")
            }
            .menuStyle(.button)
            .buttonStyle(.borderless)
            .menuIndicator(.hidden)
            .tint(Color.secondary)
            .fixedSize()

            Toggle("Keep \(folder.name) on this Mac", isOn: $isOn)
                .toggleStyle(.switch)
                .controlSize(.small)
                .labelsHidden()
                .disabled(controller.isBusy)
        }
        .padding(.vertical, 2)
        .contextMenu {
            actions
        }
    }

    private var detail: String {
        folder.isSynced ? folder.activityLabel ?? folder.shortPath : "Not on this Mac"
    }

    @ViewBuilder
    private var actions: some View {
        if folder.isSynced {
            Button("Show in Finder") {
                controller.openFolder(folder.path)
            }
        }
        Button("Open in Browser") {
            controller.openFolderInBrowser(folder)
        }
        if folder.isSynced {
            Divider()
            Button("Change Location…") {
                onChangeLocation()
            }
            .disabled(controller.isBusy)
        }
        if folder.canDelete == true {
            Divider()
            Button("Move to Trash in Skrin…", role: .destructive) {
                onTrash()
            }
            .disabled(controller.isBusy)
        }
    }
}

private struct NewFolder: Identifiable {
    let id = UUID()
    let path: String
}

/// Adds a folder from this Mac to Skrin.
private struct AddFolderSheet: View {
    @ObservedObject var controller: AgentController
    @Environment(\.dismiss) private var dismiss

    @State private var path: String
    @State private var name: String
    @State private var kind = "personal"

    init(controller: AgentController, path: String) {
        self.controller = controller
        _path = State(initialValue: path)
        _name = State(initialValue: URL(fileURLWithPath: path).lastPathComponent)
    }

    private var trimmedName: String {
        name.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            VStack(alignment: .leading, spacing: 4) {
                Text("Add a folder to Skrin")
                    .font(.headline)
                Text("Its files are copied to your server, and stay in sync from then on.")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }

            if let error = controller.errorMessage, !error.isEmpty {
                SkrinAlertBanner(message: error) {
                    controller.errorMessage = nil
                }
            }

            Form {
                TextField("Name:", text: $name)

                LabeledContent("Location:") {
                    HStack(spacing: 8) {
                        Text(SkrinFormat.shortPath(path))
                            .lineLimit(1)
                            .truncationMode(.middle)
                            .help(path)
                        Spacer(minLength: 0)
                        Button("Change…") {
                            changeLocation()
                        }
                    }
                }

                LabeledContent("Access:") {
                    VStack(alignment: .leading, spacing: 6) {
                        Picker("Access", selection: $kind) {
                            Text("Private").tag("personal")
                            Text("Shared").tag("shared")
                        }
                        .pickerStyle(.segmented)
                        .labelsHidden()

                        Text(kind == "shared" ? "You can invite people to it in Skrin." : "Only you can see it.")
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                    }
                }
            }
            .formStyle(.columns)

            HStack(spacing: 8) {
                Spacer()
                Button("Cancel") {
                    controller.errorMessage = nil
                    dismiss()
                }
                .keyboardShortcut(.cancelAction)

                Button {
                    add()
                } label: {
                    Text(controller.isBusy ? "Adding…" : "Add Folder")
                        .foregroundStyle(SkrinTheme.actionForeground)
                }
                .skrinProminentButton()
                .tint(SkrinTheme.action)
                .keyboardShortcut(.defaultAction)
                .disabled(controller.isBusy || trimmedName.isEmpty)
            }
        }
        .padding(20)
        .frame(width: 420)
        .tint(SkrinTheme.primary)
    }

    private func changeLocation() {
        guard let picked = controller.chooseFolder(prompt: "Choose a folder to add to Skrin", initialPath: path) else {
            return
        }
        // A name that was typed in stays.
        if trimmedName.isEmpty || trimmedName == URL(fileURLWithPath: path).lastPathComponent {
            name = URL(fileURLWithPath: picked).lastPathComponent
        }
        path = picked
    }

    private func add() {
        Task { @MainActor in
            if await controller.createVolume(name: trimmedName, kind: kind, path: path) {
                dismiss()
            }
        }
    }
}

/// Moves a folder to Trash on the server. It asks for the folder's name, since it affects everyone who uses it.
private struct TrashFolderSheet: View {
    @ObservedObject var controller: AgentController
    let folder: AgentFolder
    @Environment(\.dismiss) private var dismiss

    @State private var typedName = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            VStack(alignment: .leading, spacing: 4) {
                Text("Move “\(folder.name)” to Trash in Skrin?")
                    .font(.headline)
                Text(explanation)
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }

            if let error = controller.errorMessage, !error.isEmpty {
                SkrinAlertBanner(message: error) {
                    controller.errorMessage = nil
                }
            }

            VStack(alignment: .leading, spacing: 6) {
                Text("Type “\(folder.name)” to confirm.")
                TextField("Folder name", text: $typedName, prompt: Text(folder.name))
                    .textFieldStyle(.roundedBorder)
                    .labelsHidden()
                    .disableAutocorrection(true)
            }

            HStack(spacing: 8) {
                Spacer()
                Button("Cancel") {
                    controller.errorMessage = nil
                    dismiss()
                }
                .keyboardShortcut(.cancelAction)

                Button {
                    moveToTrash()
                } label: {
                    Text(controller.isBusy ? "Moving…" : "Move to Trash")
                        .foregroundStyle(SkrinTheme.alertForeground)
                }
                .skrinProminentButton()
                .tint(SkrinTheme.alert)
                .disabled(controller.isBusy || typedName != folder.name)
            }
        }
        .padding(20)
        .frame(width: 420)
        .tint(SkrinTheme.primary)
    }

    private var explanation: String {
        let who = folder.isShared ? "It stops syncing for everyone who uses it. " : "It stops syncing on all your devices. "
        return who + "You can restore it from Trash in Skrin for 30 days, and files that are already on a Mac stay there."
    }

    private func moveToTrash() {
        Task { @MainActor in
            if await controller.deleteVolume(id: folder.id) {
                dismiss()
            }
        }
    }
}
