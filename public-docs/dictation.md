---
title: Dictation
description: Speak into the prompt box through a transcription service you choose.
summary: "sMind can add a microphone button to the prompt box that records, sends the audio to an OpenAI-compatible transcription service you choose, and puts the text at the cursor without sending it. It is off by default. This page shows how to set it up and where it works."
order: 43
---

# Dictation

You may not need this. macOS, Windows and phone keyboards have their own
dictation, and it works in the prompt box with nothing to set up.

sMind's button is for when you want to choose the speech service yourself.

## Turn it on

1. Run `smind tools enable dictation`, or use **Settings > Tools**.
2. In **Settings > Tools > Dictation service**, enter the endpoint of any
   OpenAI-compatible `/audio/transcriptions` service, such as
   `http://127.0.0.1:8000/v1`. There is no default. Model and language are
   optional. A local service may need no key.

These settings can only be changed from a browser on the daemon's own machine.
The same values can go in `config.yaml`:

```yaml
dictation:
  endpoint: http://127.0.0.1:8000/v1
  model: whisper-1
  language: en
```

The key is not in that file. It is [write-only](write-only-secrets.md): set or
clear it in Settings. Changing the endpoint's host in Settings removes it.

## Use it

Press the microphone, speak, and press it again. The text appears at the cursor
and is not sent until you send it. **Esc** cancels.

The daemon sends the recording to your service and does not write it to disk or
log it. A long recording stops by itself when it reaches the size one message to
the daemon can hold, which is much smaller over a relay. Agents cannot use any
of this.

## Where it works

- A browser on `localhost` or over https. Browsers give no microphone to other
  plain-http pages.
- The Windows desktop app, if WebView2 asks for the microphone. This is not
  tested.
- Not in the macOS or Linux desktop apps yet.
