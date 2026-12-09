//! The desktop bundled-UI loopback proxy (ADR-0013): a Rust-side HTTP
//! server that serves the bundled `web/packages/ui` build and
//! reverse-proxies `/api/*` + `/ws` to whichever connection is
//! currently selected, gated by a per-launch secret cookie. See
//! `(removed 2026-12-09, see git history)` and
//! `(removed 2026-12-09, see git history)`.

pub mod bounded;
pub mod connections;
pub mod secret;
pub mod server;

pub use connections::{Connection, ConnectionKind, Registry, SshTarget, UnsupportedConnection};
pub use server::{serve, serve_preferring, AssetSource, ProxyState};
