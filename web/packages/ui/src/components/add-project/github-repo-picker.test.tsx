import { act } from "react";
import { createEvent, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { GitHubRepoPicker } from "@/components/add-project/github-repo-picker";
import { DaemonQueryProvider } from "@/lib/query/daemon-query-provider";
import { createQueryClient } from "@/lib/query/query-client";
import { formatRelativeTime } from "@/lib/relative-time";
import type { ForgeRepoItem } from "@/lib/types";
import type { WsClient } from "@/lib/ws-client";
import { FakeWsClient } from "@/test/fake-ws-client";
import { renderWithClientProp } from "@/test/render-with-daemon";

const repo: ForgeRepoItem = { fullName: "acme/widget", description: "A useful widget", private: true, defaultBranch: "main", cloneUrl: "https://github.com/acme/widget.git", sshUrl: "git@github.com:acme/widget.git", updatedAt: "2026-01-02T03:04:05Z" };
const other = { ...repo, fullName: "acme/another", private: false };
function setup() {
  const client = new FakeWsClient();
  const props = { client: client as unknown as WsClient, hostName: "Build Mac", onPick: vi.fn(), onClose: vi.fn(), onNavigateSettings: vi.fn() };
  const view = renderWithClientProp(<GitHubRepoPicker {...props} />);
  const calls = () => client.calls.filter((call) => call.method === "forge.repos");
  const answer = async (items: ForgeRepoItem[], index = 0, hasMore = false) => {
    await act(async () => client.nth("forge.repos", index).resolve({ forge: "github", items, hasMore, nextCursor: hasMore ? "page2" : undefined }));
  };
  return { client, props, view, calls, answer };
}
afterEach(() => vi.useRealTimers());

it("github_repo_picker_single_fetch_on_rerenders", async () => {
  const { view, props, calls, answer } = setup();
  await answer([repo]);
  for (let i = 0; i < 5; i++) view.rerender(<GitHubRepoPicker {...props} hostName={`Build Mac ${i}`} />);
  expect(calls()).toHaveLength(1);
  expect(calls()[0]!.params).toEqual({ limit: 30 });
});

it("github_repo_picker_search_keyboard_and_states", async () => {
  vi.useFakeTimers();
  const { calls, props, answer } = setup();
  expect(screen.getByTestId("github-repo-loading")).toBeInTheDocument();
  const input = screen.getByTestId("github-repo-search");
  const emptyEnter = createEvent.keyDown(input, { key: "Enter" });
  fireEvent(input, emptyEnter);
  expect(emptyEnter.defaultPrevented).toBe(true);
  await answer([repo, other], 0, true);
  expect(screen.getByText(repo.fullName)).toBeInTheDocument();
  expect(screen.getByText("Private")).toBeInTheDocument();
  expect(screen.getByText("Public")).toBeInTheDocument();
  expect(screen.getAllByText(repo.description)).toHaveLength(2);
  expect(screen.getAllByText(formatRelativeTime(repo.updatedAt))).toHaveLength(2);
  const scrollIntoView = vi.fn();
  const options = screen.getAllByRole("option");
  for (const opt of options) opt.scrollIntoView = scrollIntoView;
  fireEvent.keyDown(input, { key: "ArrowUp" });
  expect(options[1]).toHaveAttribute("aria-selected", "true");
  expect(scrollIntoView).toHaveBeenCalledWith({ block: "nearest" });
  fireEvent.keyDown(input, { key: "ArrowDown" });
  expect(options[0]).toHaveAttribute("aria-selected", "true");
  fireEvent.keyDown(input, { key: "ArrowDown" });
  const enter = createEvent.keyDown(input, { key: "Enter" });
  fireEvent(input, enter);
  expect(enter.defaultPrevented).toBe(true);
  expect(props.onPick).toHaveBeenLastCalledWith(other, "https");
  fireEvent.click(screen.getByRole("radio", { name: "SSH" }));
  fireEvent.click(screen.getAllByTestId("github-repo-item")[0]!);
  expect(props.onPick).toHaveBeenLastCalledWith(repo, "ssh");
  fireEvent.click(screen.getByTestId("github-repo-load-more"));
  expect(calls()[1]!.params).toEqual({ cursor: "page2", limit: 30 });
  await answer([{ ...repo, fullName: "acme/third" }], 1);
  expect(screen.getAllByRole("option")).toHaveLength(3);
  expect(screen.queryByTestId("github-repo-load-more")).toBeNull();
  for (const value of ["n", "no", "none"]) {
    fireEvent.change(input, { target: { value } });
    await act(async () => vi.advanceTimersByTime(90));
  }
  expect(calls()).toHaveLength(2);
  await act(async () => vi.advanceTimersByTime(209));
  expect(calls()).toHaveLength(2);
  await act(async () => vi.advanceTimersByTime(1));
  expect(calls()).toHaveLength(3);
  expect(calls()[2]!.params).toEqual({ query: "none", limit: 30 });
  await answer([], 2);
  expect(screen.getByTestId("github-repo-empty")).toHaveTextContent("No repositories match “none”.");
  const escape = createEvent.keyDown(input, { key: "Escape" });
  fireEvent(input, escape);
  expect(escape.defaultPrevented).toBe(true);
  expect(props.onClose).toHaveBeenCalledOnce();
});

it("github_repo_picker_rate_limit_no_retry", async () => {
  vi.useFakeTimers();
  vi.setSystemTime(new Date("2026-11-30T12:00:00Z"));
  const client = new FakeWsClient();
  const queryClient = createQueryClient();
  const props = { client: client as unknown as WsClient, hostName: "Build Mac", onPick: vi.fn(), onClose: vi.fn(), onNavigateSettings: vi.fn() };
  const calls = () => client.calls.filter((call) => call.method === "forge.repos");
  const wrap = () => (
    <DaemonQueryProvider queryClient={queryClient} client={client as unknown as WsClient} events={null}>
      <GitHubRepoPicker {...props} />
    </DaemonQueryProvider>
  );
  const first = render(wrap());
  await act(async () => client.nth("forge.repos").reject({
    code: "forge_rate_limited",
    message: "GitHub is rate-limiting requests. Try again later.",
    data: { retryAt: "2026-11-30T12:01:00Z" },
  }));
  expect(screen.getByTestId("github-repo-error")).toHaveTextContent("GitHub is rate-limiting requests. Try again later.");
  expect(screen.getByTestId("github-repo-retry")).toBeDisabled();
  // Unmounting and remounting with the same QueryClient must NOT auto-retry the failed request.
  first.unmount();
  const second = render(wrap());
  expect(calls()).toHaveLength(1);
  expect(screen.getByTestId("github-repo-retry")).toBeDisabled();
  // Once retryAt elapses, deliberate retry is enabled.
  await act(async () => vi.advanceTimersByTime(60_000));
  expect(calls()).toHaveLength(1);
  expect(screen.getByTestId("github-repo-retry")).not.toBeDisabled();
  fireEvent.click(screen.getByTestId("github-repo-retry"));
  expect(calls()).toHaveLength(2);
  second.unmount();
});

it("github_repo_picker_forbidden_and_stale_refresh", async () => {
  vi.useFakeTimers();
  vi.setSystemTime(new Date("2026-11-30T12:00:00Z"));
  const client = new FakeWsClient();
  const queryClient = createQueryClient();
  const props = { client: client as unknown as WsClient, hostName: "Build Mac", onPick: vi.fn(), onClose: vi.fn(), onNavigateSettings: vi.fn() };
  const calls = () => client.calls.filter((call) => call.method === "forge.repos");
  const wrap = () => (
    <DaemonQueryProvider queryClient={queryClient} client={client as unknown as WsClient} events={null}>
      <GitHubRepoPicker {...props} />
    </DaemonQueryProvider>
  );
  const first = render(wrap());
  await act(async () => client.nth("forge.repos", 0).resolve({ forge: "github", items: [repo], hasMore: false }));
  first.unmount();
  // Within 60s, reopening reuses cache without refetching.
  await act(async () => vi.advanceTimersByTime(30_000));
  const second = render(wrap());
  expect(calls()).toHaveLength(1);
  second.unmount();
  // Past 60s, reopening refreshes stale successful results.
  await act(async () => vi.advanceTimersByTime(31_000));
  const third = render(wrap());
  expect(calls()).toHaveLength(2);
  await act(async () => client.nth("forge.repos", 1).reject({
    code: "forge_forbidden",
    message: "GitHub denied access. Check your token permissions or organization SSO authorization.",
  }));
  expect(screen.getByTestId("github-repo-error")).toHaveTextContent("GitHub denied access. Check your token permissions or organization SSO authorization.");
  third.unmount();
});

it("github_repo_picker_unauthenticated_links_settings", async () => {
  const { client, props } = setup();
  const openSettings = vi.fn();
  window.addEventListener("smind:open-settings", openSettings);
  try {
    await act(async () => client.nth("forge.repos").reject({ code: "forge_unauthenticated", message: "GitHub isn't signed in on the daemon host." }));
    expect(screen.getByText("GitHub isn't signed in on Build Mac.")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("github-repo-settings-link"));
    expect(props.onNavigateSettings).toHaveBeenCalledOnce();
    expect(openSettings.mock.calls[0]![0].detail).toEqual({ sectionId: "github" });
  } finally { window.removeEventListener("smind:open-settings", openSettings); }
});

it("github_repo_picker_cli_missing_and_empty", async () => {
  const first = setup();
  await act(async () => first.client.nth("forge.repos").reject({ code: "forge_cli_missing", message: "gh missing" }));
  expect(screen.getByText("The GitHub CLI (gh) isn't installed on Build Mac.")).toBeInTheDocument();
  first.view.unmount();
  const second = setup();
  await second.answer([]);
  expect(screen.getByTestId("github-repo-empty")).toHaveTextContent("No repositories found.");
});
