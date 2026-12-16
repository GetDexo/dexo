# Dexo privacy

Dexo runs on your computer. The current build has no Dexo account, cloud sync, analytics, advertising, or telemetry. It does not send download history to GetDexo. Source code and issue reports are hosted on GitHub, which has its own privacy terms.

## Data on your computer

The local service saves job URLs, destination paths, states, errors, and progress in `jobs.json` under your user config directory (`dexo`, or `DEXO_HOME` when set). A URL's query string may contain a temporary access token supplied by the site, so treat job history, CLI output, and screenshots of the UI as potentially sensitive. Dexo rejects usernames and passwords embedded in HTTP(S) URLs. It stores queue limits in `settings.json` and a private service token in the same directory. Temporary download parts and recovery data may remain until a job finishes or you remove them. Anyone with access to these files may be able to see your download history; keep the token private.

The service listens on `127.0.0.1:39009` and requires that token for its API. The CLI, local UI, and browser native messaging host use the same service. The current UI is a local browser page served by Dexo. `dxo ui` and `dexo-desktop` launch it with a short-lived, single-use code in the browser URL fragment; the page exchanges that code for the service token and keeps the token in that tab's session storage. Closing the tab clears that tab's copy. Local processes with access to the browser profile or a launch code may still gain access to the queue. Do not expose the service port or token to other machines.

## Browser handoff

The browser extensions submit a selected link, pasted URL, or current page URL when you use a link command or popup action. An optional switch can also hand off new browser downloads; it is off by default and requests the browser's `downloads` permission when enabled. With that switch on, the extension sees each new download's URL and state and forwards eligible HTTP(S) URLs to the local native host. It skips private-window downloads, downloads started by other extensions, and URLs with embedded credentials. It does not read cookies, request headers, or page contents, and it does not scan past download history. The browser download is canceled only if Dexo confirms a queued job; if handoff fails, the browser continues. The popup keeps the last 10 jobs submitted from that browser, including their URLs and job IDs, in browser-local extension storage so it can refresh their status. Removing the extension clears that browser's copy according to the browser's storage behavior.

## Network requests

For direct files, Dexo contacts the supplied download URL and may follow redirects. The destination server and intermediaries can observe the usual request metadata, such as your IP address. If you set an HTTP proxy for a file or Metalink job, that proxy sees the destination and handles the job's requests; Dexo rejects proxy URLs containing credentials. Anonymous FTP downloads use unencrypted FTP, so network intermediaries may also see requested paths and file data. SFTP asks your local SSH agent to authenticate and checks `known_hosts`; Dexo does not store your private keys or passwords. Torrent jobs may contact trackers, DHT nodes, and peers; those participants can see your network address and the torrent you request. The HTTP proxy setting does not apply to torrents. For site jobs, Dexo invokes an optional, separately installed `yt-dlp` executable with the URL; yt-dlp and any helper it uses may contact the site and other services. Dexo does not add browser cookies or authorization headers to these requests in the current build.

## Your control

Use `dxo ps -a` to inspect saved jobs. Use `dxo rm JOB_ID` or “Remove from history” in the UI to remove a completed, failed, or canceled job record; downloaded files stay in place. Cancel an active job before removing it. Automatic retention settings are not yet available. You can stop Dexo and remove its state directory to erase all local job history and the service token. This also removes recovery metadata and means paused jobs cannot be resumed. Removing downloaded files is a separate action. If you installed a browser native host, unregister it with `dexo-host-install -uninstall -chrome -edge -firefox` before deleting its binaries.

For a security issue, follow [SECURITY.md](SECURITY.md). For a privacy question, open a [GitHub issue](https://github.com/GetDexo/dexo/issues) without including private URLs or tokens.
