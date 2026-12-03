---
v: 1
milestone: "Export a chat as one self-contained HTML page (#1125)"
base: origin/develop
planRef: "#1125"
acs:
  - id: AC1
    text: "Export produces one UTF-8 HTML file that opens without daemon, external styles, fonts, scripts, trackers or network-fetched media."
    covers: { tests: [chat_html_export_offline_no_network] }
  - id: AC2
    text: "File includes chat/task title, export time and ordered available user/assistant turns across runs; tool output readable with native disclosure elements."
    covers: { tests: [chat_html_export_multi_run_order] }
  - id: AC3
    text: "HTML, Markdown, tool output and filenames are escaped or sanitized. Active content and unsafe link protocols never execute."
    covers: { tests: [chat_html_export_untrusted_markup_and_link_protocols] }
  - id: AC4
    text: "Export does not silently fetch provider-native history. Pruned, missing or truncated sections are marked; full history uses existing action before export."
    covers: { tests: [chat_html_export_pruned_history_marked] }
  - id: AC5
    text: "Include attachment names/types and inline already-loaded supported images within declared size cap. Missing or omitted binary contents are marked."
    covers: { tests: [chat_html_export_attachments_and_size_cap] }
  - id: AC6
    text: "No credentials/daemon tokens/hidden tool config/new permission details. Preview states transcript may be sensitive."
    covers: { tests: [chat_html_export_empty_unicode_and_filename] }
  - id: AC7
    text: "Empty chat, multiple runs, Unicode, large output, filename sanitization, download cancellation and failed history read leave chat unchanged."
    covers: { tests: [chat_html_export_cancel_and_read_failure] }
tests:
  - { name: chat_html_export_multi_run_order, run: "cd web/packages/ui && bunx vitest run src/lib/chat-html-export.test.ts -t chat_html_export_multi_run_order", timeoutSec: 180 }
  - { name: chat_html_export_offline_no_network, run: "cd web/packages/ui && bunx vitest run src/lib/chat-html-export.test.ts -t chat_html_export_offline_no_network", timeoutSec: 180 }
  - { name: chat_html_export_untrusted_markup_and_link_protocols, run: "cd web/packages/ui && bunx vitest run src/lib/chat-html-export.test.ts -t chat_html_export_untrusted_markup_and_link_protocols", timeoutSec: 180 }
  - { name: chat_html_export_pruned_history_marked, run: "cd web/packages/ui && bunx vitest run src/lib/chat-html-export.test.ts -t chat_html_export_pruned_history_marked", timeoutSec: 180 }
  - { name: chat_html_export_attachments_and_size_cap, run: "cd web/packages/ui && bunx vitest run src/lib/chat-html-export.test.ts -t chat_html_export_attachments_and_size_cap", timeoutSec: 180 }
  - { name: chat_html_export_empty_unicode_and_filename, run: "cd web/packages/ui && bunx vitest run src/lib/chat-html-export.test.ts -t chat_html_export_empty_unicode_and_filename", timeoutSec: 180 }
  - { name: chat_html_export_cancel_and_read_failure, run: "cd web/packages/ui && bunx vitest run src/lib/chat-html-export.test.ts -t chat_html_export_cancel_and_read_failure", timeoutSec: 180 }
writeScope:
  paths:
    - web/packages/ui
    - docs/ui.md
    - docs/plans/active
---