//! The native app is written in Swift. The relay's end-to-end encryption is not something to write twice, so this
//! small program lends it the desktop app's Rust client.
//!
//!     smind-link preview <folder>        reads a pairing link from stdin, prints what it leads to
//!     smind-link add <folder>            the same, and saves the pairing
//!     smind-link forget <folder> <id>    deletes a pairing and its device key
//!     smind-link run <folder> <id>       connects, and carries messages until stdin closes
//!
//! `run` speaks in frames both ways: a length (4 bytes, big endian), then that many bytes, the first of which says what
//! follows. In: `m` a message for the daemon, `p` its password. Out: `m` a message from the daemon, `s` the state as
//! JSON. No secret is ever printed or passed as an argument.

use std::future::Future;
use std::io::Read;
use std::path::Path;
use std::pin::Pin;
use std::process::ExitCode;
use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::task::{Context, Wake, Waker};

use base64::engine::general_purpose::URL_SAFE_NO_PAD;
use base64::Engine;
use serde_json::json;
use smind_daemon_client::proxy::connections::connection_id_for_relay;
use smind_daemon_client::relay::client::{self, RelayOptions, Status};
use smind_daemon_client::relay::pairing::Offer;
use smind_daemon_client::relay::pairing_store::{self, RelayPairing};
use smind_daemon_client::relay::{device, password::MAX_PASSWORD_BYTES};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::sync::broadcast::{self, error::RecvError};
use tokio::sync::mpsc;

const MAX_LINK_BYTES: u64 = 16 << 10;
const MAX_FRAME_BYTES: usize = 64 << 20;
/// What may wait for an app that is slow to read. Far more than a busy terminal prints while the app draws.
const MAX_WAITING_BYTES: usize = 256 << 20;

fn main() -> ExitCode {
    let args: Vec<String> = std::env::args().skip(1).collect();
    let args: Vec<&str> = args.iter().map(String::as_str).collect();
    let done = match args.as_slice() {
        ["preview", folder] => read_link().and_then(|l| pair(Path::new(folder), &l, false)),
        ["add", folder] => read_link().and_then(|l| pair(Path::new(folder), &l, true)),
        ["forget", folder, id] => forget(Path::new(folder), id),
        ["run", folder, id] => run(Path::new(folder), id),
        _ => Err("usage: smind-link preview|add|forget|run <folder> [id]".into()),
    };
    match done {
        Ok(()) => ExitCode::SUCCESS,
        Err(e) => {
            eprintln!("{e}");
            ExitCode::FAILURE
        }
    }
}

fn read_link() -> Result<String, String> {
    let mut link = String::new();
    std::io::stdin().take(MAX_LINK_BYTES + 1).read_to_string(&mut link).map_err(|e| e.to_string())?;
    if link.len() as u64 > MAX_LINK_BYTES {
        return Err("That is not a pairing link: it is too long.".into());
    }
    Ok(link.trim().to_string())
}

/// The same checks as the desktop app's. No error repeats the link, which holds a secret.
fn parse(link: &str) -> Result<(Offer, String), String> {
    if link.is_empty() {
        return Err("Paste a pairing link.".into());
    }
    let offer = Offer::parse_url(link).map_err(|e| e.to_string())?;
    if offer.workspace_id.trim().is_empty() {
        return Err("This pairing link does not name a host.".into());
    }
    if offer.secret.is_empty() {
        return Err("This pairing link has no secret.".into());
    }
    // Empty means a certificate that the system trusts. Anything else must be a whole SHA-256, and is never read as
    // empty: that would drop a check that the link asked for.
    let pin = &offer.relay_fingerprint;
    if !pin.is_empty() && (pin.len() != 64 || !pin.bytes().all(|b| b.is_ascii_hexdigit())) {
        return Err("This pairing link has a broken certificate fingerprint.".into());
    }
    let address = offer.native_grpc_address()?;
    Ok((offer, address))
}

/// The first and last 8 characters of the key, in fours, as the other apps show it.
fn fingerprint(key: &[u8; 32]) -> String {
    let key = URL_SAFE_NO_PAD.encode(key);
    let end = key.len() - 8;
    format!("{} {} … {} {}", &key[..4], &key[4..8], &key[end..end + 4], &key[end + 4..])
}

fn pair(folder: &Path, link: &str, save: bool) -> Result<(), String> {
    let (offer, address) = parse(link)?;
    let id = connection_id_for_relay(&offer.workspace_id, &address);
    let known = pairing_store::load(folder, &id).ok().flatten();
    let same = known.as_ref().is_some_and(|k| k.daemon_public_key == offer.public_key && k.relay_fingerprint == offer.relay_fingerprint);
    if save {
        let kept = pairing_store::save(folder, &id, &RelayPairing::from_offer(&offer, address))
            .and_then(|()| device::load_or_create_key(folder, &id).map(|_| ()));
        if let Err(e) = kept {
            // Without its key a pairing is of no use.
            if known.is_none() {
                let _ = pairing_store::delete(folder, &id);
            }
            return Err(e.to_string());
        }
    }
    let relay = url::Url::parse(&offer.relay)
        .ok()
        .and_then(|u| u.host_str().map(|h| u.port().map_or(h.to_string(), |p| format!("{h}:{p}"))))
        .unwrap_or_else(|| offer.relay.clone());
    println!(
        "{}",
        json!({
            "id": id, "host": offer.workspace_id, "relay": relay, "fingerprint": fingerprint(&offer.public_key),
            "pinned": !offer.relay_fingerprint.is_empty(),
            "known": if known.is_none() { "new" } else if same { "same" } else { "changed" },
        })
    );
    Ok(())
}

fn forget(folder: &Path, id: &str) -> Result<(), String> {
    pairing_store::delete(folder, id).map_err(|e| e.to_string())?;
    device::delete_key(folder, id).map_err(|e| e.to_string())
}

fn state(status: &Status, session: u64) -> Vec<u8> {
    let mut value = json!({ "state": status.state_name(), "session": session });
    match status {
        Status::AwaitingApproval { device_id } | Status::Revoked { device_id } => value["device"] = json!(device_id),
        Status::Refused { message, .. } => value["message"] = json!(message),
        Status::PasswordLocked { retry_after_secs } => value["wait"] = json!(retry_after_secs),
        _ => {}
    }
    value.to_string().into_bytes()
}

/// Runs a future inside of the very call that wakes it, on that thread.
struct InPlace {
    future: Mutex<Option<Pin<Box<dyn Future<Output = ()> + Send>>>>,
    woken: AtomicBool,
}

impl Wake for InPlace {
    fn wake(self: Arc<Self>) {
        self.woken.store(true, Ordering::SeqCst);
        while self.woken.load(Ordering::SeqCst) {
            // Whoever runs it now looks at the flag again afterwards.
            let Ok(mut future) = self.future.try_lock() else { return };
            self.woken.store(false, Ordering::SeqCst);
            let waker = Waker::from(self.clone());
            if future.as_mut().is_some_and(|f| f.as_mut().poll(&mut Context::from_waker(&waker)).is_ready()) {
                *future = None;
            }
        }
    }
}

/// Takes the daemon's messages off the client and keeps them until the app reads them. The client holds only 64 and
/// drops older ones, and a terminal that prints a lot brings more than that before any other task or thread gets a turn.
/// So each one is taken while the client still hands it over.
fn collect(mut messages: broadcast::Receiver<Vec<u8>>) -> (mpsc::UnboundedReceiver<Result<Vec<u8>, String>>, Arc<AtomicUsize>) {
    let (keep, kept) = mpsc::unbounded_channel();
    let waiting = Arc::new(AtomicUsize::new(0));
    let bytes = waiting.clone();
    let taking = async move {
        loop {
            let next = match messages.recv().await {
                Ok(message) if bytes.fetch_add(message.len(), Ordering::SeqCst) + message.len() <= MAX_WAITING_BYTES => Ok(message),
                // Some are gone for good. A new connection reads everything again.
                Ok(_) | Err(RecvError::Lagged(_)) => Err("The app fell behind.".to_string()),
                Err(RecvError::Closed) => return,
            };
            let failed = next.is_err();
            if keep.send(next).is_err() || failed {
                return;
            }
        }
    };
    // Unconstrained: the client's task would otherwise run out of turns in the middle, and this would wait forever.
    let taking = Box::pin(tokio::task::unconstrained(taking));
    Arc::new(InPlace { future: Mutex::new(Some(taking)), woken: AtomicBool::new(false) }).wake();
    (kept, waiting)
}

/// Runs until one side is done. A read of stdin that still waits is left behind: ending the runtime the usual way would
/// wait for it, and the app would never learn that this has ended.
fn run(folder: &Path, id: &str) -> Result<(), String> {
    let runtime = tokio::runtime::Builder::new_current_thread().enable_all().build().map_err(|e| e.to_string())?;
    let ended = runtime.block_on(carry(folder, id));
    runtime.shutdown_background();
    ended
}

async fn carry(folder: &Path, id: &str) -> Result<(), String> {
    let pairing = pairing_store::load(folder, id).map_err(|e| e.to_string())?.ok_or("This computer is not paired with that host any more.")?;
    let mut options = match device::load_or_create_key(folder, id) {
        Ok(key) => RelayOptions::identity(Arc::new(key)),
        Err(e) => RelayOptions::key_unavailable(e.to_string()),
    };
    // Another name than the desktop app's, so that the two can be told apart in the daemon's list of devices.
    options.label = "sMind Native (macOS)".into();
    let (relay, _task) = client::spawn(pairing, options);
    let (mut messages, waiting) = collect(relay.subscribe());
    let mut status = relay.status();

    let writer = async {
        let mut out = tokio::io::stdout();
        loop {
            // The state goes out before the messages of the session it speaks of.
            let (kind, body) = tokio::select! {
                biased;
                changed = status.changed() => {
                    if changed.is_err() { return Ok(()) }
                    let now = status.borrow_and_update().clone();
                    (b's', state(&now, relay.stats().fresh_sessions.load(Ordering::SeqCst)))
                }
                message = messages.recv() => match message {
                    Some(message) => {
                        let message = message?;
                        waiting.fetch_sub(message.len(), Ordering::SeqCst);
                        (b'm', message)
                    }
                    None => return Ok(()),
                },
            };
            let head = u32::try_from(body.len() + 1).map_err(|_| "A message is too long.".to_string())?.to_be_bytes();
            let sent = async {
                out.write_all(&head).await?;
                out.write_all(&[kind]).await?;
                out.write_all(&body).await?;
                out.flush().await
            };
            sent.await.map_err(|e| e.to_string())?;
        }
    };

    let reader = async {
        let mut input = tokio::io::stdin();
        let mut state = relay.status();
        let mut session = None;
        loop {
            let mut head = [0u8; 4];
            // The app is gone, or is done with this connection.
            if input.read_exact(&mut head).await.is_err() {
                return Ok(());
            }
            let length = u32::from_be_bytes(head) as usize;
            if length == 0 || length > MAX_FRAME_BYTES {
                return Err("The app sent a broken frame.".to_string());
            }
            let mut body = vec![0u8; length];
            input.read_exact(&mut body).await.map_err(|e| e.to_string())?;
            let kind = body.remove(0);
            match kind {
                b'm' => {
                    // A daemon that started over gets nothing that was meant for its last session: the app has reported
                    // it as failed by then, and the user may do it again.
                    state.wait_for(|s| matches!(s, Status::Connected)).await.map_err(|_| "The relay connection ended.")?;
                    let now = relay.stats().fresh_sessions.load(Ordering::SeqCst);
                    if *session.get_or_insert(now) != now {
                        return Err("The daemon started a new session.".to_string());
                    }
                    relay.send(body).await?
                }
                b'p' if body.len() <= MAX_PASSWORD_BYTES => relay.set_password(String::from_utf8(body).map_err(|_| "Not a password.")?),
                _ => return Err("The app sent a frame of an unknown kind.".to_string()),
            }
        }
    };

    tokio::select! { ended = writer => ended, ended = reader => ended }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// The client can go through a whole burst before anything else on its thread runs.
    #[tokio::test]
    async fn a_burst_is_kept_whole() {
        let (from_client, messages) = broadcast::channel(64);
        let (mut kept, waiting) = collect(messages);
        for n in 0..10_000u32 {
            from_client.send(n.to_be_bytes().to_vec()).unwrap();
        }
        assert_eq!(waiting.load(Ordering::SeqCst), 40_000);
        for n in 0..10_000u32 {
            assert_eq!(kept.recv().await.unwrap().unwrap(), n.to_be_bytes());
        }
        drop(from_client);
        assert!(kept.recv().await.is_none());
    }
}
