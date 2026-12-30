"""Karaoke separation service for go_media_downloader.

POST / (or /separate) with the song as multipart field "file" answers the
instrumental (vocals removed by Demucs, model htdemucs) as FLAC. One song is
separated at a time; further requests wait. GET /health answers "ok".
"""
import asyncio
import os
import shutil
import subprocess
import tempfile

from fastapi import FastAPI, File, HTTPException, UploadFile
from fastapi.responses import FileResponse, PlainTextResponse
from starlette.background import BackgroundTask

MODEL = os.environ.get("DEMUCS_MODEL", "htdemucs")
JOBS = os.environ.get("DEMUCS_JOBS", "0")  # 0: demucs' default
app = FastAPI(title="karaoke-separator")
lock = asyncio.Lock()


def separate(src: str, out: str) -> str:
    cmd = ["python", "-m", "demucs", "--two-stems=vocals", "-n", MODEL, "--flac", "-o", out]
    if JOBS != "0":
        cmd += ["-j", JOBS]
    run = subprocess.run(cmd + [src], capture_output=True, text=True)
    if run.returncode != 0:
        raise RuntimeError(run.stderr[-500:] or "demucs failed")
    name = os.path.splitext(os.path.basename(src))[0]
    result = os.path.join(out, MODEL, name, "no_vocals.flac")
    if not os.path.exists(result):
        raise RuntimeError("demucs wrote no instrumental")
    return result


@app.get("/health", response_class=PlainTextResponse)
def health():
    return "ok"


@app.post("/")
@app.post("/separate")
async def instrumental(file: UploadFile = File(...)):
    work = tempfile.mkdtemp(prefix="karaoke-")
    ext = os.path.splitext(file.filename or "")[1].lower() or ".audio"
    src = os.path.join(work, "song" + ext)
    with open(src, "wb") as f:
        shutil.copyfileobj(file.file, f)
    try:
        async with lock:
            result = await asyncio.to_thread(separate, src, os.path.join(work, "out"))
    except Exception as e:  # noqa: BLE001 - the caller gets the reason
        shutil.rmtree(work, ignore_errors=True)
        raise HTTPException(status_code=500, detail=str(e))
    return FileResponse(result, media_type="audio/flac", filename="instrumental.flac",
                        background=BackgroundTask(shutil.rmtree, work, ignore_errors=True))
