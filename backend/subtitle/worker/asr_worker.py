#!/usr/bin/env python3
"""Japanese speech-to-text worker for Muse subtitles.

Runs inside the faster-whisper virtual environment. The Go backend starts one
process per audio chunk and reads newline-delimited JSON progress events from
stdout. The final segment list is written to --output atomically so a killed
process never leaves a half-written cache file behind.
"""

import argparse
import json
import os
import sys
import traceback

_DLL_DIRS = []


def emit(payload):
    sys.stdout.write(json.dumps(payload, ensure_ascii=False) + "\n")
    sys.stdout.flush()


def setup_cuda_dll_dirs():
    """Make pip-installed NVIDIA runtime DLLs loadable on Windows.

    ctranslate2 looks up cublas64_12.dll / cudnn64_9.dll by name. The wheels
    install them under site-packages/nvidia/*/bin, which is not on PATH, so a
    bare `WhisperModel(device="cuda")` fails before loading the model.
    """
    if os.name != "nt":
        return
    seen = set()
    for base in sys.path:
        if not base or not os.path.isdir(base):
            continue
        nvidia = os.path.join(base, "nvidia")
        if not os.path.isdir(nvidia) or nvidia in seen:
            continue
        seen.add(nvidia)
        for sub in ("cublas", "cudnn", "cuda_nvrtc"):
            bindir = os.path.join(nvidia, sub, "bin")
            if not os.path.isdir(bindir):
                continue
            try:
                _DLL_DIRS.append(os.add_dll_directory(bindir))
            except OSError:
                pass
            os.environ["PATH"] = bindir + os.pathsep + os.environ.get("PATH", "")



def resolve_compute_type(device, requested):
    if requested and requested != "auto":
        return requested
    return "int8_float16" if device == "cuda" else "int8"


def resolve_device_and_compute_type(requested_device, requested_compute_type):
    device = (requested_device or "auto").strip().lower()
    if device == "auto":
        device = "cpu"
        try:
            import ctranslate2

            if ctranslate2.get_cuda_device_count() > 0:
                device = "cuda"
        except Exception:
            device = "cpu"
    return device, resolve_compute_type(device, requested_compute_type)

def main():
    sys.stdout.reconfigure(encoding="utf-8")
    sys.stderr.reconfigure(encoding="utf-8")
    parser = argparse.ArgumentParser()
    parser.add_argument("--audio", required=True)
    parser.add_argument("--model", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--language", default="ja")
    parser.add_argument("--device", default="auto")
    parser.add_argument("--compute-type", default="auto")
    parser.add_argument("--beam-size", type=int, default=5)
    args = parser.parse_args()

    setup_cuda_dll_dirs()
    from faster_whisper import WhisperModel

    device, compute_type = resolve_device_and_compute_type(args.device, args.compute_type)
    emit({"type": "stage", "stage": "loading_model"})
    try:
        model = WhisperModel(args.model, device=device, compute_type=compute_type)
    except Exception:
        if args.device != "auto" or device == "cpu":
            raise
        # "Auto" promises a CPU fallback: a machine may advertise a CUDA device
        # while missing the NVIDIA runtime DLLs or a compatible driver.
        device, compute_type = "cpu", resolve_compute_type("cpu", args.compute_type)
        model = WhisperModel(args.model, device=device, compute_type=compute_type)

    # condition_on_previous_text=False is deliberate: it stops Whisper from
    # looping a hallucinated phrase across music / moaning stretches. Do not
    # pass initial_prompt: Whisper treats Japanese instruction-style prompts as
    # content and echoes them over non-speech stretches ("句読点を含めて...").
    kwargs = {
        "language": args.language,
        "beam_size": args.beam_size,
        "vad_filter": True,
        "vad_parameters": {"min_silence_duration_ms": 300, "speech_pad_ms": 200},
        "condition_on_previous_text": False,
        "word_timestamps": True,
        "temperature": [0.0, 0.2, 0.4, 0.6, 0.8, 1.0],
        "compression_ratio_threshold": 2.4,
        "log_prob_threshold": -1.0,
        "no_speech_threshold": 0.6,
    }

    segments_iter, info = model.transcribe(args.audio, **kwargs)
    duration = float(getattr(info, "duration", 0.0) or 0.0)
    emit({"type": "stage", "stage": "transcribing", "duration": duration})

    segments = []
    for seg in segments_iter:
        words = []
        raw_words = getattr(seg, "words", None) or []
        for word in raw_words:
            words.append(
                {
                    "start": float(word.start),
                    "end": float(word.end),
                    "word": word.word,
                    "probability": float(getattr(word, "probability", 0.0) or 0.0),
                }
            )
        segments.append(
            {
                "start": float(seg.start),
                "end": float(seg.end),
                "text": (seg.text or "").strip(),
                "avgLogprob": float(getattr(seg, "avg_logprob", 0.0) or 0.0),
                "noSpeechProb": float(getattr(seg, "no_speech_prob", 0.0) or 0.0),
                "compressionRatio": float(getattr(seg, "compression_ratio", 0.0) or 0.0),
                "words": words,
            }
        )
        emit({"type": "progress", "processed": float(seg.end), "duration": duration})

    payload = {
        "model": args.model,
        "language": getattr(info, "language", args.language) or args.language,
        "duration": duration,
        "segments": segments,
    }
    tmp = args.output + ".tmp"
    with open(tmp, "w", encoding="utf-8") as handle:
        json.dump(payload, handle, ensure_ascii=False)
    os.replace(tmp, args.output)
    emit({"type": "done", "segments": len(segments), "duration": duration})


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:  # noqa: BLE001 - reported to the Go side verbatim
        traceback.print_exc()
        emit({"type": "error", "message": str(exc)})
        sys.exit(1)
