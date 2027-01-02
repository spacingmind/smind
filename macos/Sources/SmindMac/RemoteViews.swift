import CoreImage.CIFilterBuiltins
import SmindKit
import SwiftUI

/// A switch of the daemon's config.yaml, with what it costs to turn it.
struct ConfigToggle: View {
    let key: String
    let warning: (Bool) -> String?
    let tool: ToolSet?
    let title: String
    let help: String
    @Environment(AppModel.self) private var app
    init(key: ConfigSwitch.Key, title: String, help: String) {
        self.key = key.rawValue
        self.title = title
        self.help = help
        warning = key.warning
        tool = nil
    }

    init(_ tool: ToolSet) {
        key = tool.key
        title = tool.title
        help = tool.summary
        warning = tool.warning
        self.tool = tool
    }

    @State private var saved: ConfigSwitch?
    @State private var doing = Doing()
    @State private var asks = false
    @State private var isTurned = false

    private struct Trigger: Equatable { var count, round: Int }
    @State private var round = 0

    @ViewBuilder var body: some View {
        Group {
            if let saved = saved ?? tool?.fallback {
                Toggle(isOn: Binding { saved.isOn } set: { isOn in if warning(isOn) != nil { asks = true } else { turn(isOn) } }) {
                    Text(title)
                    Text(help)
                    if let name = saved.override { Text("\(name) decides this in the daemon's environment.").foregroundStyle(.caution) }
                    if saved.writable == false, saved.override == nil { Text("Only the daemon's own computer can change this.") }
                    if (tool?.restart ?? saved.restart) == true { Text(isTurned ? "Saved. It counts after the daemon was restarted." : "Counts after a restart of the daemon.") }
                }
                .disabled(doing.isBusy || saved.writable != true || saved.override != nil)
            } else {
                LabeledContent {
                    if doing.errors["read"] == nil { ProgressView().controlSize(.small) }
                } label: {
                    Text(title)
                    Text(help)
                }
            }
        }
        // Of a group, each of its views would get one: so the error stands outside.
        .task(id: Trigger(count: app.hub.changes.count(["config."]), round: round)) {
            guard let client = app.hub.changes.client else { return }
            if let now = await doing.read("read", { try await ConfigSwitch.read(client, key) }) { saved = now }
        }
        .confirmationDialog(saved?.isOn == true ? "Turn off “\(title)”?" : "Turn on “\(title)”?", isPresented: $asks) {
            Button(saved?.isOn == true ? "Turn Off" : "Turn On") { turn(saved?.isOn != true) }
        } message: {
            Text(warning(saved?.isOn != true) ?? "")
        }
        ErrorText(doing.errors["read"] ?? doing.errors["set"])
    }

    private func turn(_ isOn: Bool) {
        guard let client = app.hub.changes.client else { return }
        Task {
            if await doing.run("set", { try await ConfigSwitch.set(client, key, isOn) }) { isTurned = true }
            round += 1
        }
    }
}

/// How other devices reach this daemon.
struct RemotePage: View {
    struct Value { var tailscale: Tailscale?; var tailscaleError: String?; var devices: RemoteAccess.Devices? }

    var body: some View {
        DaemonPage(topics: ["config.", "relay."]) { client in
            let access = RemoteAccess(client)
            var value = Value()
            do { value.tailscale = try await access.tailscale() } catch { value.tailscaleError = error.localizedDescription }
            value.devices = try await access.devices()
            return value
        } content: { RemoteForm(value: $0, source: $1) }
    }
}

enum RemoteSheet: Identifiable {
    case password, pair(browser: Bool), rename(PairedDevice), relayLink, joinRelay
    var id: String {
        switch self {
        case .password: "password"
        case .pair(let browser): "pair \(browser)"
        case .rename(let device): "rename \(device.id)"
        case .relayLink: "link"
        case .joinRelay: "join"
        }
    }
}

struct RemoteForm: View {
    @Environment(AppModel.self) private var app
    let value: RemotePage.Value
    let source: PageSource
    @State private var doing = Doing()
    @State private var sheet: RemoteSheet?
    @State private var leaving: Int?
    @State private var revoking: PairedDevice?

    private var access: RemoteAccess { RemoteAccess(source.client) }

    var body: some View {
        Form {
            tailscale
            if let devices = value.devices { relay(devices) } else {
                Section("Through a Relay") {
                    Text("This daemon waits at no relay, so phones and browsers elsewhere cannot reach it. Join one with a relay link.").foregroundStyle(.secondary)
                }
            }
            Section {
                LabeledContent {
                    Button("Join a Relay…") { sheet = .joinRelay }
                } label: {
                    Text("Relay of this daemon")
                    Text("Takes a link that a relay's owner made.")
                }
                if value.devices != nil {
                    LabeledContent {
                        Button("Make a Link…") { sheet = .relayLink }
                    } label: {
                        Text("Another daemon at the same relay")
                        Text("Makes the link that the other daemon joins with.")
                    }
                }
            }
        }
        .formStyle(.grouped)
        .sheet(item: $sheet) { RemoteSheetView(sheet: $0, source: source) }
        .confirmationDialog("Turn off Tailscale?", isPresented: Binding { leaving != nil } set: { if !$0 { leaving = nil } }, presenting: leaving) { _ in
            Button("Turn Off", role: .destructive) { turn(false, confirmed: true) }
        } message: { count in
            Text(count == 1 ? "One connection goes through it now and is cut off." : "\(count) connections go through it now and are cut off.")
        }
        .confirmationDialog(revoking.map { "Shut out \($0.name)?" } ?? "", isPresented: Binding { revoking != nil } set: { if !$0 { revoking = nil } }, presenting: revoking) { device in
            Button("Shut Out", role: .destructive) { act { try await access.revoke(device.id) } }
        } message: { _ in Text("It can no longer connect until you approve it again.") }
        // A device that asks to be let in is not announced.
        .task {
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(5))
                if !Task.isCancelled { source.reload() }
            }
        }
    }

    @ViewBuilder private var tailscale: some View {
        Section("Tailscale") {
            if let state = value.tailscale {
                Toggle(isOn: Binding { state.enabled || state.isOpenAnyway } set: { turn($0) }) {
                    Text("Reachable in your Tailscale network")
                    Text(state.text)
                    if !state.canSet { Text("Only the daemon's own computer can change this.") }
                }
                .disabled(doing.isBusy || !state.canSet || state.isOpenAnyway)
                if !state.installed, let page = URL(string: "https://tailscale.com/download") { Link("Get Tailscale", destination: page) }
                if let url = state.url {
                    LabeledContent("Address") {
                        Text(url).font(.code(.callout)).textSelection(.enabled)
                        Button("Copy") { NSPasteboard.general.copy(url) }
                    }
                }
                if state.isUnguarded { Label("There is no password: every device in the network can use this daemon.", systemImage: "exclamationmark.triangle").foregroundStyle(.caution) }
                ErrorText(doing.errors["tailscale"])
                LabeledContent {
                    Button(state.hasPassword ? "Change…" : "Set…") { sheet = .password }
                } label: {
                    Text("Password of the daemon")
                    Text(state.hasPassword ? "Asked of everyone who comes from elsewhere." : "None is set.")
                }
            } else { ErrorText(value.tailscaleError) }
        }
    }

    private func relay(_ devices: RemoteAccess.Devices) -> some View {
        Section {
            ForEach(devices.all) { device in
                LabeledContent {
                    if device.isBrowser { Pill(text: "Browser") }
                    if device.state != "approved" { Pill(text: device.state == "pending" ? "Asks to be let in" : "Shut out", tone: device.state == "pending" ? .warning : .calm) }
                    if device.state != "approved" { Button("Let In") { act { try await access.approve(device.id) } }.disabled(doing.isBusy) }
                    Menu("Actions for \(device.name)", systemImage: "ellipsis") {
                        Button("Rename…") { sheet = .rename(device) }
                        if device.state != "revoked" { Button("Shut Out…", role: .destructive) { revoking = device } }
                    }
                    .labelStyle(.iconOnly).menuStyle(.button).buttonStyle(.borderless).menuIndicator(.hidden).fixedSize()
                } label: {
                    Text(device.name)
                    Text(detail(device))
                }
            }
            if devices.all.isEmpty { Text("No device yet.").foregroundStyle(.secondary) }
            ErrorText(doing.errors["device"])
            LabeledContent {
                if let window = devices.window, window.expiresAt > .now {
                    Text("Open until \(window.expiresAt.formatted(date: .omitted, time: .shortened)), \(window.remaining) left").foregroundStyle(.secondary)
                } else {
                    Button("Open") { act { try await access.openWindow() } }.disabled(doing.isBusy)
                }
            } label: {
                Text("Let new devices in for a while")
                Text("Phones that you pair meanwhile need no approval.")
            }
            HStack {
                Button("Pair a Browser…") { sheet = .pair(browser: true) }
                Button("Pair Another Mac…") { sheet = .pair(browser: false) }
            }
        } header: {
            Text("Through the Relay")
        }
    }

    private func detail(_ device: PairedDevice) -> String {
        var parts = [String(device.id.prefix(8))]
        if device.connected == true { parts.append("connected now") } else if let seen = device.lastSeen { parts.append("seen \(seen.formatted(.relative(presentation: .named)))") }
        if let push = device.push { parts.append(push ? "gets notifications" : "no notifications") }
        return parts.joined(separator: " · ")
    }

    private func act(_ work: @escaping @MainActor () async throws -> Void) {
        Task { if await doing.run("device", work) { source.reload() } }
    }

    private func turn(_ isOn: Bool, confirmed: Bool = false) {
        Task {
            await doing.run("tailscale") {
                let state = try await access.setTailscale(isOn, confirmed: confirmed)
                if state.confirmationRequired == true { leaving = state.connections }
            }
            source.reload()
        }
    }
}

struct RemoteSheetView: View {
    let sheet: RemoteSheet
    let source: PageSource

    var body: some View {
        switch sheet {
        case .password: PasswordSheet(source: source)
        case .pair(let browser): PairSheet(forBrowser: browser, source: source)
        case .rename(let device): RenameDeviceSheet(device: device, source: source)
        case .relayLink: RelayLinkSheet(source: source)
        case .joinRelay: JoinRelaySheet(source: source)
        }
    }
}

private struct PasswordSheet: View {
    let source: PageSource
    @State private var password = ""
    @State private var again = ""

    var body: some View {
        ActionSheet(title: "Password of the daemon", action: "Save", isEnabled: !password.isEmpty && password == again) {
            try await RemoteAccess(source.client).setPassword(password)
            source.reload()
            return true
        } content: {
            Form {
                SecureField("Password", text: $password)
                SecureField("Once more", text: $again)
            }
            if !again.isEmpty, password != again { Text("They are not the same.").foregroundStyle(.caution) }
            Text("Whoever connects from another device has to know it. Connections on the daemon's own computer do not.").foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
        }
    }
}

private struct RenameDeviceSheet: View {
    let device: PairedDevice
    let source: PageSource
    @State private var label = ""

    var body: some View {
        let typed = label.trimmingCharacters(in: .whitespaces)
        ActionSheet(title: "Rename \(device.name)", action: "Rename", isEnabled: !typed.isEmpty && typed != device.label) {
            try await RemoteAccess(source.client).rename(device.id, to: typed)
            source.reload()
            return true
        } content: {
            TextField("Name", text: $label).textFieldStyle(.roundedBorder)
        }
        .onAppear { label = device.label }
    }
}

/// A link with its code for a camera. It lets somebody in, so it is only made when asked for and goes with the sheet.
struct PairSheet: View {
    let forBrowser: Bool
    let source: PageSource
    @State private var address = ""
    @State private var offer: PairingOffer?

    var body: some View {
        ActionSheet(title: forBrowser ? "Pair a browser" : "Pair another Mac", action: "Make Link", isFinished: offer != nil, mustStay: true) {
            offer = try await RemoteAccess(source.client).offer(forBrowser: forBrowser, at: address.trimmingCharacters(in: .whitespaces))
            source.reload()
            return false
        } content: {
            if let offer { shown(offer) } else if forBrowser {
                TextField("Address of the web app", text: $address, prompt: Text("Leave empty for app.spacingmind.com")).textFieldStyle(.roundedBorder)
                Text("For one that you host yourself: https, or http on this computer.").foregroundStyle(.secondary)
            } else {
                Text("On the other Mac, add a relay connection in the settings and paste the link. Compare the relay's address and the daemon's key there.")
                    .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    @ViewBuilder private func shown(_ offer: PairingOffer) -> some View {
        if let image = Self.code(offer.url) {
            Image(nsImage: image).interpolation(.none).resizable().frame(width: 220, height: 220).frame(maxWidth: .infinity).accessibilityLabel("The link as a code for a camera")
        }
        HStack {
            Text(offer.url).font(.code(.caption)).lineLimit(2).truncationMode(.middle).textSelection(.enabled)
            Spacer()
            Button("Copy") { NSPasteboard.general.copy(offer.url) }
        }
        if let warning = offer.warning, !warning.isEmpty { Label(warning, systemImage: "exclamationmark.triangle").foregroundStyle(.caution).fixedSize(horizontal: false, vertical: true) }
        if forBrowser, let host = URL(string: offer.url)?.host() { Text("The page comes from \(host). Pair only if you trust it.").foregroundStyle(.secondary) }
        TimelineView(.periodic(from: .now, by: 1)) { time in
            Text(offer.expiresAt > time.date
                ? "Until \(offer.expiresAt.formatted(date: .omitted, time: .shortened)) one new device is let in by itself. After that the link still works, but you approve the device here."
                : "The time is over. The link still works, but you approve the device here.")
                .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
        }
    }

    static func code(_ text: String) -> NSImage? {
        let filter = CIFilter.qrCodeGenerator()
        filter.message = Data(text.utf8)
        filter.correctionLevel = "M"
        guard let image = filter.outputImage, let drawn = CIContext().createCGImage(image, from: image.extent) else { return nil }
        // Cameras want a light edge around it, in dark windows too.
        let size = CGSize(width: drawn.width + 8, height: drawn.height + 8)
        return NSImage(size: size, flipped: false) { rect in
            NSColor.white.setFill()
            rect.fill()
            NSGraphicsContext.current?.imageInterpolation = .none
            NSGraphicsContext.current?.cgContext.draw(drawn, in: rect.insetBy(dx: 4, dy: 4))
            return true
        }
    }
}

private struct RelayLinkSheet: View {
    let source: PageSource
    @State private var host = ""
    @State private var isSocket = false
    @State private var links: (grpc: String, socket: String)?

    var body: some View {
        ActionSheet(title: "Link for another daemon", action: "Make Link", isEnabled: !host.allSatisfy(\.isWhitespace), isFinished: links != nil, mustStay: true) {
            links = try await RemoteAccess(source.client).relayLinks(host: host.trimmingCharacters(in: .whitespaces))
            return false
        } content: {
            if let links {
                Picker("Way", selection: $isSocket) {
                    Text("Direct (gRPC)").tag(false)
                    Text("Web socket").tag(true)
                }
                .pickerStyle(.segmented)
                Text(isSocket ? "Goes through web proxies too." : "Faster, for a daemon with a free way to the relay.").foregroundStyle(.secondary)
                let link = isSocket ? links.socket : links.grpc
                HStack {
                    Text(link).font(.code(.caption)).lineLimit(3).truncationMode(.middle).textSelection(.enabled)
                    Spacer()
                    Button("Copy") { NSPasteboard.general.copy(link) }
                }
                Label("It holds a secret. Give it only to the other daemon.", systemImage: "exclamationmark.triangle").foregroundStyle(.caution)
            } else {
                TextField("Id of the other host", text: $host).textFieldStyle(.roundedBorder)
            }
        }
    }
}

struct JoinRelaySheet: View {
    let source: PageSource
    @State private var text = ""
    @State private var isDone = false

    var body: some View {
        let link = Result { try RelayLink(text) }
        ActionSheet(title: "Join a relay", action: "Join", isEnabled: (try? link.get()) != nil, isFinished: isDone) {
            try await RemoteAccess(source.client).connect(to: text.trimmingCharacters(in: .whitespacesAndNewlines))
            text = ""
            isDone = true
            return false
        } content: {
            if isDone { Text("Saved. The daemon goes there after its next start.") } else {
                SecureField("Relay link", text: $text, prompt: Text("relay://…")).textFieldStyle(.roundedBorder)
                switch link {
                case .success(let link):
                    LabeledContent("Relay", value: link.address)
                    LabeledContent("This daemon is called", value: link.host)
                    LabeledContent("Way", value: link.isSocket ? "Web socket" : "gRPC")
                    LabeledContent("Fingerprint") {
                        Text(link.fingerprint.isEmpty ? "Not in the link. The public certificate is checked." : link.fingerprint).font(.code(.caption)).textSelection(.enabled)
                    }
                case .failure(let error): if !text.isEmpty { Text(error.localizedDescription).foregroundStyle(.caution) }
                }
            }
        }
    }
}
