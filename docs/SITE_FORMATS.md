# Site format selection

Site jobs can request one yt-dlp format ID. Leave `format` empty to use yt-dlp's default choice. Dexo validates IDs as 1–64 ASCII letters, digits, dots, underscores, or hyphens, beginning with a letter or digit; this intentionally excludes arbitrary yt-dlp format expressions and command options. The selected ID is stored with the queued job, so pause, resume, and service restart retain it. Playlist download remains off unless explicitly requested.

Set `audio_format` through the UI or `dxo add -type site -audio-format mp3` to extract audio only. Supported values are `best`, `aac`, `alac`, `flac`, `m4a`, `mp3`, `opus`, `vorbis`, and `wav`; an empty value keeps the normal video/site default. Dexo asks yt-dlp for `bestaudio/best` unless a format ID is also supplied, then invokes its audio extraction postprocessor. A selected format ID can therefore choose a different source. Audio extraction requires FFmpeg and ffprobe. The chosen audio format is stored on the job and survives pause, resume, and restart. The direct `dxo site -audio-format mp3 URL` command provides the same extraction without a queued job.

The authenticated local endpoint `GET /v1/site/formats?url=...` runs yt-dlp's `--list-formats` for one HTTP(S) URL and responds with JSON `{ "text": "..." }`. The UI shows this text and lets the user enter an ID. Discovery is limited to 25 seconds and 128 KiB of output. An installed yt-dlp is required; no browser cookies or authentication headers are passed. Dexo invokes yt-dlp with `--ignore-config` so user configuration is not loaded and rejects URLs containing embedded credentials. Site availability and format IDs can change between discovery and download.

yt-dlp option reference: [official README](https://github.com/yt-dlp/yt-dlp/blob/master/README.md#general-options).

## Live site progress

While a site job runs, Dexo reads yt-dlp's newline progress template and publishes the current media item's downloaded bytes and known or estimated total through the shared job API. The UI labels the bar **Current media**; it may reset when a playlist advances to another item and is not an aggregate playlist percentage. If yt-dlp cannot determine a total, the UI shows received bytes without a percentage. Progress text is parsed from bounded lines; unrelated output is ignored. Pausing or canceling a job stops yt-dlp through the job context and prevents late progress callbacks from updating its state. Actual site and postprocessing behavior depends on the installed yt-dlp and FFmpeg versions.
