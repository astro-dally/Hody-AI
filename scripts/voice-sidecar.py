#!/usr/bin/env python3
"""Local faster-whisper (STT) + Piper (TTS) HTTP sidecar for Hody Voice Mode.

Run with no API keys:
    pip install faster-whisper piper-tts
    python3 scripts/voice-sidecar.py --port 8177

Environment variables:
    HODY_WHISPER_MODEL   Whisper model size/path (default: base)
    HODY_WHISPER_DEVICE  Inference device (default: cpu)
    HODY_WHISPER_COMPUTE CTranslate2 compute type (default: int8)
    HODY_PIPER_MODEL     Path to Piper .onnx voice model (required for /tts)
"""

from __future__ import annotations

import argparse
import io
import json
import os
import shutil
import subprocess
import tempfile
import wave
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from typing import Any


def load_whisper():
    from faster_whisper import WhisperModel  # type: ignore

    model_name = os.environ.get("HODY_WHISPER_MODEL", "base")
    device = os.environ.get("HODY_WHISPER_DEVICE", "cpu")
    compute = os.environ.get("HODY_WHISPER_COMPUTE", "int8")
    return WhisperModel(model_name, device=device, compute_type=compute)


_whisper_model: Any = None


def get_whisper():
    global _whisper_model
    if _whisper_model is None:
        _whisper_model = load_whisper()
    return _whisper_model


def synthesize_piper(text: str, language: str) -> bytes:
    model_path = os.environ.get("HODY_PIPER_MODEL", "")
    if model_path and shutil.which("piper"):
        with tempfile.NamedTemporaryFile(suffix=".wav", delete=False) as tmp:
            out_path = tmp.name
        try:
            proc = subprocess.run(
                ["piper", "--model", model_path, "--output_file", out_path],
                input=text.encode("utf-8"),
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
                check=False,
            )
            if proc.returncode != 0:
                raise RuntimeError(proc.stderr.decode("utf-8", errors="replace"))
            with open(out_path, "rb") as f:
                return f.read()
        finally:
            if os.path.exists(out_path):
                os.remove(out_path)

    if model_path:
        try:
            from piper.voice import PiperVoice  # type: ignore

            voice = PiperVoice.load(model_path)
            buf = io.BytesIO()
            with wave.open(buf, "wb") as wf:
                voice.synthesize(text, wf)
            return buf.getvalue()
        except ImportError:
            pass

    raise RuntimeError(
        "Piper TTS is not configured. Set HODY_PIPER_MODEL=/path/to/voice.onnx and install piper-tts."
    )


def parse_multipart(content_type: str, body: bytes) -> dict[str, tuple[str | None, bytes]]:
    import email.parser

    raw = f"Content-Type: {content_type}\r\nMIME-Version: 1.0\r\n\r\n".encode("utf-8") + body
    msg = email.parser.BytesParser().parsebytes(raw)
    fields: dict[str, tuple[str | None, bytes]] = {}
    if not msg.is_multipart():
        return fields
    for part in msg.get_payload():
        name = part.get_param("name", header="content-disposition")
        filename = part.get_filename()
        payload = part.get_payload(decode=True) or b""
        if name:
            fields[name] = (filename, payload)
    return fields


class SidecarHandler(BaseHTTPRequestHandler):
    def log_message(self, format: str, *args: Any) -> None:
        return

    def _send_json(self, code: int, data: Any) -> None:
        raw = json.dumps(data).encode("utf-8")
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def do_GET(self) -> None:
        if self.path == "/health":
            self._send_json(200, {"status": "ok"})
            return
        self._send_json(404, {"error": "not found"})

    def do_POST(self) -> None:
        length = int(self.headers.get("Content-Length", "0"))
        body = self.rfile.read(length)
        if self.path == "/stt":
            self._handle_stt(body)
        elif self.path == "/tts":
            self._handle_tts(body)
        else:
            self._send_json(404, {"error": "not found"})

    def _handle_stt(self, body: bytes) -> None:
        try:
            fields = parse_multipart(self.headers.get("Content-Type", ""), body)
            if "file" not in fields:
                self._send_json(400, {"error": "missing file field"})
                return
            _, audio_bytes = fields["file"]
            lang = fields["language"][1].decode("utf-8").strip() if "language" in fields else None
            if lang == "":
                lang = None
            prompt = fields["initial_prompt"][1].decode("utf-8").strip() if "initial_prompt" in fields else None
            if prompt == "":
                prompt = None

            with tempfile.NamedTemporaryFile(suffix=".wav", delete=False) as tmp:
                tmp.write(audio_bytes)
                tmp_path = tmp.name
            try:
                model = get_whisper()
                segments, info = model.transcribe(
                    tmp_path,
                    language=lang,
                    initial_prompt=prompt,
                    word_timestamps=True,
                )
                texts = []
                words = []
                for seg in segments:
                    texts.append(seg.text.strip())
                    for w in getattr(seg, "words", []) or []:
                        words.append({"text": w.word.strip(), "start": w.start, "end": w.end})
                self._send_json(
                    200,
                    {
                        "transcript": " ".join(t for t in texts if t).strip(),
                        "language": getattr(info, "language", lang or ""),
                        "words": words,
                    },
                )
            finally:
                if os.path.exists(tmp_path):
                    os.remove(tmp_path)
        except Exception as exc:
            self._send_json(500, {"error": str(exc)})

    def _handle_tts(self, body: bytes) -> None:
        try:
            req = json.loads(body.decode("utf-8"))
            text = (req.get("text") or "").strip()
            lang = (req.get("language") or "en-IN").strip()
            if not text:
                self._send_json(400, {"error": "text is required"})
                return
            wav_bytes = synthesize_piper(text, lang)
            self.send_response(200)
            self.send_header("Content-Type", "audio/wav")
            self.send_header("Content-Length", str(len(wav_bytes)))
            self.end_headers()
            self.wfile.write(wav_bytes)
        except Exception as exc:
            self._send_json(500, {"error": str(exc)})


def main() -> None:
    parser = argparse.ArgumentParser(description="Hody local voice sidecar (faster-whisper + Piper)")
    parser.add_argument("--host", default="127.0.0.1")
    parser.add_argument("--port", type=int, default=8177)
    args = parser.parse_args()
    srv = ThreadingHTTPServer((args.host, args.port), SidecarHandler)
    print(f"Hody local voice sidecar listening on http://{args.host}:{args.port}", flush=True)
    srv.serve_forever()


if __name__ == "__main__":
    main()
