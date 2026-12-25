import SmindKit
import SwiftUI

struct GitHubPage: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        DaemonPage(topics: ["forge."]) { try await GitHubAccess.read($0) } content: { access, source in
            GitHubForm(access: access, source: source, isLocal: app.connections.selected.isLocal)
        }
    }
}

struct GitHubForm: View {
    let access: GitHubAccess
    let source: PageSource
    let isLocal: Bool
    @State private var token = ""
    @State private var host = ""
    @State private var doing = Doing()
    @State private var leaving: GitHubAccess.Host?

    var body: some View {
        let typed = host.trimmingCharacters(in: .whitespaces), canType = access.cli.installed && access.canSetToken == true
        Form {
            Section {
                if !access.cli.installed {
                    Label("The GitHub program `gh` is not installed on the daemon's computer. Install it there first.", systemImage: "exclamationmark.triangle").foregroundStyle(.caution)
                }
                ForEach(access.signedIn) { host in
                    LabeledContent {
                        if host.canSignOut { Button("Sign Out…") { leaving = host }.disabled(doing.isBusy) }
                    } label: {
                        Text("\(host.login ?? "Signed in") on \(host.host)")
                        Text(host.summary)
                    }
                }
                if access.cli.installed, access.signedIn.isEmpty { Text("Not signed in.") }
                ErrorText(doing.errors["out"])
            } footer: {
                Text("Pull requests, issues and pushes go through `gh`\(access.cli.version.map { " \($0)" } ?? "") on the daemon's computer.").foregroundStyle(.secondary)
            }
            if access.cli.installed {
                Section {
                    if !canType {
                        Text("Others could read what this connection carries, so no token goes over it. Connect over SSH, the relay or TLS.").foregroundStyle(.caution)
                    }
                    SecureField("Token", text: $token)
                    TextField("Host", text: $host, prompt: Text("github.com"))
                    HStack {
                        if doing.busy.contains("in") { ProgressView().controlSize(.small) }
                        Spacer()
                        Button("Sign In", action: signIn).disabled(token.allSatisfy(\.isWhitespace) || !typed.isEmpty && !GitHubAccess.isHost(typed) || doing.isBusy)
                    }
                    ErrorText(doing.errors["in"])
                } header: {
                    Text("Sign In With a Token")
                } footer: {
                    Text("It goes once to `gh`, and this app does not keep it. A classic token needs the scopes repo and read:org." + (isLocal ? " Or run `gh auth login` in a terminal." : ""))
                        .foregroundStyle(.secondary)
                }
                .disabled(!canType)
            }
        }
        .formStyle(.grouped)
        .confirmationDialog(leaving.map { "Sign out of \($0.host)?" } ?? "", isPresented: Binding { leaving != nil } set: { if !$0 { leaving = nil } }, presenting: leaving) { host in
            Button("Sign Out", role: .destructive) {
                Task { if await doing.run("out", { try await GitHubAccess.signOut(source.client, host: host.host) }) { source.reload() } }
            }
        } message: { _ in
            Text("The daemon's computer forgets the sign-in, for every program that uses gh. Pull requests and pushes over https stop until you sign in again.")
        }
    }

    private func signIn() {
        let secret = token.trimmingCharacters(in: .whitespacesAndNewlines), host = host.trimmingCharacters(in: .whitespaces)
        // Wrong or right, it does not stay in a field.
        token = ""
        Task {
            if await doing.run("in", { try await GitHubAccess.signIn(source.client, token: secret, host: host) }) {
                self.host = ""
                source.reload()
            }
        }
    }
}
