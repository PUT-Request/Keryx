#!/usr/bin/env python3
"""Keryx TTS Worker — Kokoro ONNX subprocess bridge.

Protocol:
  Go -> stdin:  [4 bytes BE length][JSON request]
  Python -> stdout: [4 bytes BE length][PCM16 LE audio chunk]
                    [4 bytes BE length][JSON {"type":"done"}]
  On error:   [4 bytes BE length][JSON {"type":"error","error":"..."}]
  On start:   [4 bytes BE length][JSON {"type":"ready"}]
"""

import sys
import json
import struct
import os
import numpy as np

SCRIPT_DIR = os.path.dirname(os.path.abspath(__file__))
MODEL_DIR = os.path.join(SCRIPT_DIR, "..", "..", "models")
MODEL_PATH = os.path.join(MODEL_DIR, "kokoro-v1.0.onnx")
VOICES_PATH = os.path.join(MODEL_DIR, "voices-v1.0.bin")

def write_frame(f, data: bytes):
    """Write a length-prefixed frame to stdout."""
    f.write(struct.pack(">I", len(data)))
    f.write(data)
    f.flush()

def read_frame(f) -> bytes:
    """Read a length-prefixed frame from stdin."""
    raw = f.read(4)
    if len(raw) < 4:
        return b""
    length = struct.unpack(">I", raw)[0]
    if length > 10 * 1024 * 1024:
        raise ValueError(f"Frame too large: {length}")
    data = f.read(length)
    if len(data) < length:
        return b""
    return data

def main():
    stdout = sys.stdout.buffer
    stdin = sys.stdin.buffer

    # Load Kokoro ONNX with explicit paths
    try:
        if not os.path.exists(MODEL_PATH):
            write_frame(stdout, json.dumps({
                "type": "error",
                "error": f"Model not found: {MODEL_PATH}"
            }).encode())
            sys.exit(1)

        if not os.path.exists(VOICES_PATH):
            write_frame(stdout, json.dumps({
                "type": "error",
                "error": f"Voices not found: {VOICES_PATH}"
            }).encode())
            sys.exit(1)

        from kokoro_onnx import Kokoro
        kokoro = Kokoro(MODEL_PATH, VOICES_PATH)
        write_frame(stdout, json.dumps({"type": "ready"}).encode())
    except Exception as e:
        write_frame(stdout, json.dumps({"type": "error", "error": str(e)}).encode())
        sys.exit(1)

    while True:
        try:
            raw = read_frame(stdin)
            if not raw:
                break

            req = json.loads(raw)

            if req.get("type") == "quit":
                break

            text = req.get("text", "")
            voice = req.get("voice", "af_heart")
            speed = req.get("speed", 1.0)

            if not text.strip():
                write_frame(stdout, json.dumps({"type": "done"}).encode())
                continue

            # Generate audio
            samples, sample_rate = kokoro.create(
                text,
                voice=voice,
                speed=speed,
            )

            # Convert float32 to int16 PCM
            samples_int16 = (samples * 32767).clip(-32768, 32767).astype(np.int16)

            # Stream in ~100ms chunks (2400 samples at 24kHz)
            chunk_size = 2400
            for i in range(0, len(samples_int16), chunk_size):
                chunk = samples_int16[i:i + chunk_size]
                write_frame(stdout, chunk.tobytes())

            # Signal done
            write_frame(stdout, json.dumps({"type": "done"}).encode())

        except Exception as e:
            write_frame(stdout, json.dumps({"type": "error", "error": str(e)}).encode())

if __name__ == "__main__":
    main()
