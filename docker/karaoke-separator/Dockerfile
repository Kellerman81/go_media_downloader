# Karaoke separation service for go_media_downloader (karaoke_separation_url):
# POST the song as multipart field "file", get the instrumental (vocals
# removed by Demucs) back as FLAC.
#
# Build and run (Unraid: in a terminal, in a folder with this Dockerfile and server.py):
#   docker build -t karaoke-separator .
#   docker run -d --name karaoke-separator --restart unless-stopped -p 9013:8000 karaoke-separator
# then set karaoke_separation_url = 'http://<host>:9013/' in the [general] config.
#
# CPU only; a song takes about its own length to a few times that, with
# ~2-3 GB RAM. Demucs 4.0.1 needs torchaudio < 2.1, hence torch 2.0.1 / Python 3.11.
FROM python:3.11-slim

RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg && rm -rf /var/lib/apt/lists/*

RUN pip install --no-cache-dir torch==2.0.1 torchaudio==2.0.2 --index-url https://download.pytorch.org/whl/cpu \
 && pip install --no-cache-dir demucs==4.0.1 "numpy<2" soundfile fastapi==0.115.6 "uvicorn[standard]==0.34.0" python-multipart==0.0.20

# The model is part of the image: the first song doesn't wait for a download.
RUN python -c "from demucs.pretrained import get_model; get_model('htdemucs')"

WORKDIR /app
COPY server.py .
EXPOSE 8000
CMD ["uvicorn", "server:app", "--host", "0.0.0.0", "--port", "8000"]
