import { act, fireEvent, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { Composer } from "@/components/composer/composer";
import { DICTATION_NOT_SET_UP, insertDictation } from "@/components/composer/dictation";
import { FakeWsClient } from "@/test/fake-ws-client";
import { renderWithClientProp as render } from "@/test/render-with-daemon";

const stopTrack = vi.fn();

class FakeRecorder {
  state = "inactive";
  mimeType = "audio/webm";
  stream: MediaStream;
  ondataavailable: ((e: { data: Blob }) => void) | null = null;
  onstop: (() => void) | null = null;
  constructor(stream: MediaStream) {
    this.stream = stream;
  }
  start() {
    this.state = "recording";
  }
  stop() {
    this.state = "inactive";
    this.ondataavailable?.({ data: new Blob(["opus"]) });
    this.onstop?.();
  }
}

const flush = () => act(() => new Promise<void>((resolve) => setTimeout(resolve, 0)));

function daemon(endpoint: string, enabled = true) {
  const calls: string[] = [];
  const client = new FakeWsClient();
  const base = client.call.bind(client);
  client.call = (async (method: string, params?: unknown) => {
    calls.push(method);
    if (method === "tools.list") return { sets: [{ id: "dictation", enabled }] };
    if (method === "speech.status") return { endpoint, model: "", language: "", keySet: false, maxAudioBytes: 1_000_000 };
    if (method === "speech.transcribe") return { text: "big" };
    return base(method, params);
  }) as typeof client.call;
  return { client, calls };
}

async function mount(endpoint = "http://127.0.0.1:8000/v1", enabled = true) {
  const d = daemon(endpoint, enabled);
  const onSubmit = vi.fn();
  const onStop = vi.fn();
  render(
    <Composer client={d.client} taskId={1} chatId={10} isDefaultChat boundProvider={null} connected runningRunId="run-1" queuedItems={[]} onCancelQueued={() => {}} onQueued={() => {}} onSubmit={onSubmit} onStop={onStop} />,
  );
  await flush();
  return { ...d, onSubmit, onStop, box: () => screen.getByLabelText("Prompt") as HTMLTextAreaElement };
}

const click = async (name: string) => {
  fireEvent.click(screen.getByRole("button", { name }));
  await flush();
};

describe("dictation in the composer", () => {
  beforeEach(() => {
    localStorage.clear();
    stopTrack.mockClear();
    vi.stubGlobal("MediaRecorder", FakeRecorder);
    Object.defineProperty(navigator, "mediaDevices", {
      configurable: true,
      value: { getUserMedia: vi.fn(async () => ({ getTracks: () => [{ stop: stopTrack }] })) },
    });
  });
  afterEach(() => vi.unstubAllGlobals());

  it("has no button while the set is off", async () => {
    await mount("", false);
    expect(screen.queryByRole("button", { name: "Dictate" })).toBeNull();
  });

  it("says what to configure when there is no endpoint, without asking for the microphone", async () => {
    await mount("");
    await click("Dictate");
    expect(screen.getByRole("alert").textContent).toBe(DICTATION_NOT_SET_UP);
    expect(navigator.mediaDevices.getUserMedia).not.toHaveBeenCalled();
  });

  it("inserts at the cursor and does not send", async () => {
    const d = await mount();
    fireEvent.change(d.box(), { target: { value: "a dog" } });
    d.box().setSelectionRange(1, 1);
    await click("Dictate");
    await click("Stop recording");
    await vi.waitFor(() => expect(d.box().value).toBe("a big dog"));
    expect(d.box().selectionStart).toBe(5);
    expect(d.onSubmit).not.toHaveBeenCalled();
    expect(stopTrack).toHaveBeenCalled();
  });

  it("Escape cancels the recording and leaves the running turn alone", async () => {
    const d = await mount();
    await click("Dictate");
    fireEvent.keyDown(d.box(), { key: "Escape" });
    await flush();
    expect(screen.getByRole("button", { name: "Dictate" })).toBeTruthy();
    expect(stopTrack).toHaveBeenCalled();
    expect(d.calls).not.toContain("speech.transcribe");
    expect(d.onStop).not.toHaveBeenCalled();
  });
});

describe("insertDictation", () => {
  it("replaces a selection and adds no space next to punctuation", () => {
    expect(insertDictation("say XX.", "hi", 4, 6)).toEqual({ value: "say hi.", caret: 6 });
    expect(insertDictation("", "hi", 0, 0)).toEqual({ value: "hi", caret: 2 });
  });
});
