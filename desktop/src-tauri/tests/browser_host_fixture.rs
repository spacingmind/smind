//! Run with SMIND_BROWSER_FIXTURE=1 cargo test --locked --test browser_host_fixture.
#[cfg(not(target_os = "macos"))]
fn main() {}

#[cfg(target_os = "macos")]
fn main() {
    use smind_desktop_lib::{app_context, browser_host, ipc_guard::ProxyOrigin};
    use std::io::{Read, Write};
    use std::net::TcpListener;
    use std::time::Duration;
    use tauri::{WebviewUrl, WebviewWindowBuilder};

    if std::env::var("SMIND_BROWSER_FIXTURE").as_deref() != Ok("1") {
        eprintln!("skipping native browser fixture (requires SMIND_BROWSER_FIXTURE=1)");
        return;
    }
    // Tauri can exit normally if a window closes early. Require the
    // explicit success marker from the JavaScript result as well.
    if std::env::args().nth(1).as_deref() != Some("--fixture-child") {
        let output = std::process::Command::new(std::env::current_exe().unwrap())
            .arg("--fixture-child")
            .output()
            .unwrap();
        eprintln!("{}", String::from_utf8_lossy(&output.stderr));
        assert!(
            output.status.success()
                && String::from_utf8_lossy(&output.stdout)
                    .contains("host_page_cannot_invoke passed")
        );
        return;
    }
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let url = format!("http://{}/hostile.html", listener.local_addr().unwrap());
    std::thread::spawn(move || {
        let (mut socket, _) = listener.accept().unwrap();
        let mut req = [0; 4096];
        assert!(socket.read(&mut req).unwrap() > 0);
        let page = include_str!("common/hostile.html");
        write!(socket, "HTTP/1.1 200 OK\r\nContent-Type: text/html\r\nConnection: close\r\nContent-Length: {}\r\n\r\n{page}", page.len()).unwrap();
    });
    tauri::Builder::default()
        .setup(move |app| {
            let parent = WebviewWindowBuilder::new(
                app,
                "fixture",
                WebviewUrl::External("about:blank".parse().unwrap()),
            )
            .visible(false)
            .build()
            .unwrap();
            let handle = app.handle().clone();
            let child = browser_host::build_child(
                &parent,
                ProxyOrigin::new(47123),
                1,
                false,
                url.parse().unwrap(),
                move |target| target.as_str() == url,
                move |title| match title.as_str() {
                    "isolated" => {
                        println!("host_page_cannot_invoke passed");
                        handle.exit(0);
                    }
                    "bridge" => handle.exit(1),
                    _ => {}
                },
            )
            .unwrap();
            std::thread::spawn(|| {
                std::thread::sleep(Duration::from_secs(20));
                eprintln!("hostile fixture timed out");
                std::process::exit(1);
            });
            // Retain the child until this short-lived fixture process exits.
            std::mem::forget(child);
            Ok(())
        })
        .run(app_context())
        .unwrap();
}
