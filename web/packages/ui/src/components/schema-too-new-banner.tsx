import { useEffect, useState } from "react";

import { NoticeBanner } from "@/components/ui/notice-banner";
import { desktop, isDesktop, type SchemaTooNewInfo } from "@/lib/platform";

/** Banner shown when the managed daemon refused to open a database created by a newer smind (issue 1260). */
export function SchemaTooNewBanner({ info }: { info: SchemaTooNewInfo }) {
  return (
    <NoticeBanner tone="error" testId="schema-too-new-banner">
      <div className="flex flex-col gap-0.5">
        <span className="font-medium">This local database was created by a newer version of smind.</span>
        <span className="text-muted-foreground">
          Update this app to open it. Your data is safe; the older daemon refused to open the database.
        </span>
        {info.dbPath ? (
          <span className="text-muted-foreground">
            Database: <code className="select-all break-all">{info.dbPath}</code>
          </span>
        ) : null}
        {info.logPath ? (
          <span className="text-muted-foreground">
            Log: <code className="select-all break-all">{info.logPath}</code>
          </span>
        ) : null}
      </div>
    </NoticeBanner>
  );
}

/** Desktop-only wrapper that reads daemon status and shows the banner when the schema is too new. */
export function DesktopSchemaTooNewBanner() {
  const [info, setInfo] = useState<SchemaTooNewInfo | null>(null);
  useEffect(() => {
    if (!isDesktop) return;
    let cancelled = false;
    desktop
      .daemonStatus()
      .then((s) => {
        if (!cancelled) setInfo(s.schemaTooNew ?? null);
      })
      .catch(() => {
        // Best-effort: no banner when status cannot be read.
      });
    return () => {
      cancelled = true;
    };
  }, []);
  if (!info) return null;
  return <SchemaTooNewBanner info={info} />;
}
