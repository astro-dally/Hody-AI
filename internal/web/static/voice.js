(() => {
  const micBtn = document.getElementById("mic-btn");
  const statusEl = document.getElementById("voice-status");
  const errorEl = document.getElementById("voice-error");
  const resultEl = document.getElementById("voice-result");
  const audioEl = document.getElementById("voice-audio");
  const summaryEl = document.getElementById("voice-summary");
  const transcriptEl = document.getElementById("voice-transcript");
  const ttfaEl = document.getElementById("voice-ttfa");
  const sessionLink = document.getElementById("voice-session-link");
  const form = document.getElementById("voice-form");

  if (!micBtn || !form) return;

  let recording = false;
  let audioCtx = null;
  let stream = null;
  let processor = null;
  let chunks = [];

  function setStatus(text) {
    statusEl.textContent = text;
  }

  function showError(msg) {
    errorEl.textContent = msg;
    errorEl.hidden = !msg;
  }

  function encodeWAV(floatChunks, sampleRate) {
    let total = 0;
    for (const c of floatChunks) total += c.length;
    // Downsample to 16 kHz mono PCM16.
    const targetRate = 16000;
    const ratio = sampleRate / targetRate;
    const outLen = Math.max(1, Math.floor(total / ratio));
    const merged = new Float32Array(total);
    let offset = 0;
    for (const c of floatChunks) {
      merged.set(c, offset);
      offset += c.length;
    }

    const buffer = new ArrayBuffer(44 + outLen * 2);
    const view = new DataView(buffer);
    const writeStr = (pos, str) => {
      for (let i = 0; i < str.length; i++) view.setUint8(pos + i, str.charCodeAt(i));
    };

    writeStr(0, "RIFF");
    view.setUint32(4, 36 + outLen * 2, true);
    writeStr(8, "WAVE");
    writeStr(12, "fmt ");
    view.setUint32(16, 16, true);
    view.setUint16(20, 1, true);
    view.setUint16(22, 1, true);
    view.setUint32(24, targetRate, true);
    view.setUint32(28, targetRate * 2, true);
    view.setUint16(32, 2, true);
    view.setUint16(34, 16, true);
    writeStr(36, "data");
    view.setUint32(40, outLen * 2, true);

    for (let i = 0; i < outLen; i++) {
      const idx = Math.min(merged.length - 1, Math.floor(i * ratio));
      const s = Math.max(-1, Math.min(1, merged[idx]));
      view.setInt16(44 + i * 2, s < 0 ? s * 0x8000 : s * 0x7fff, true);
    }
    return new Blob([buffer], { type: "audio/wav" });
  }

  async function sendAudio(blob) {
    showError("");
    setStatus("Diagnosing...");
    micBtn.disabled = true;

    const fd = new FormData();
    fd.append("csrf", document.getElementById("voice-csrf").value);
    fd.append("lang", document.getElementById("voice-lang").value);
    fd.append("platform", document.getElementById("voice-platform").value);
    fd.append("name", document.getElementById("voice-name").value);
    fd.append("namespace", document.getElementById("voice-namespace").value);
    fd.append("audio", blob, "query.wav");

    try {
      const resp = await fetch("/api/voice", { method: "POST", body: fd });
      if (!resp.ok) {
        throw new Error(await resp.text());
      }
      const data = await resp.json();
      summaryEl.textContent = data.spoken_summary || "";
      transcriptEl.textContent = "Heard: " + (data.corrected_transcript || data.transcript || "");
      const ttfa = data.timings && data.timings.time_to_first_audio_ms ? data.timings.time_to_first_audio_ms : 0;
      ttfaEl.textContent = "TTFA: " + ttfa + " ms";
      if (data.session_url) {
        sessionLink.href = data.session_url;
        sessionLink.hidden = false;
      } else {
        sessionLink.hidden = true;
      }
      if (data.audio_wav_base64) {
        const bin = atob(data.audio_wav_base64);
        const bytes = new Uint8Array(bin.length);
        for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
        const wavBlob = new Blob([bytes], { type: "audio/wav" });
        audioEl.src = URL.createObjectURL(wavBlob);
        audioEl.play().catch(() => {});
      }
      resultEl.hidden = false;
      setStatus("Done");
    } catch (err) {
      showError(err && err.message ? err.message : "Voice request failed");
      setStatus("Ready");
    } finally {
      micBtn.disabled = false;
    }
  }

  micBtn.addEventListener("click", async () => {
    if (!recording) {
      showError("");
      try {
        stream = await navigator.mediaDevices.getUserMedia({ audio: true });
        audioCtx = new (window.AudioContext || window.webkitAudioContext)();
        const source = audioCtx.createMediaStreamSource(stream);
        processor = audioCtx.createScriptProcessor(4096, 1, 1);
        chunks = [];
        processor.onaudioprocess = (e) => {
          if (recording) chunks.push(new Float32Array(e.inputBuffer.getChannelData(0)));
        };
        source.connect(processor);
        processor.connect(audioCtx.destination);
        recording = true;
        micBtn.textContent = "Stop & diagnose";
        setStatus("Recording...");
      } catch (err) {
        showError("Microphone unavailable: " + (err.message || err));
      }
      return;
    }

    recording = false;
    micBtn.textContent = "Start recording";
    const sampleRate = audioCtx ? audioCtx.sampleRate : 16000;
    if (processor) processor.disconnect();
    if (stream) stream.getTracks().forEach((t) => t.stop());
    if (audioCtx) await audioCtx.close();

    const wav = encodeWAV(chunks, sampleRate);
    await sendAudio(wav);
  });

  form.addEventListener("submit", async (e) => {
    const fileInput = document.getElementById("voice-file");
    if (!fileInput || !fileInput.files || fileInput.files.length === 0) return;
    e.preventDefault();
    await sendAudio(fileInput.files[0]);
  });
})();
