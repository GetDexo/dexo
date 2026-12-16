# Anonymous FTP downloads

Dexo supports single-connection anonymous FTP downloads in the persistent queue. Submit an `ftp://host/path/to/file` URL with an explicit local output filename. The service API accepts `POST /v1/jobs` with `{"type":"ftp","url":"ftp://host/path/to/file","output":"/path/to/file","parts":1}`. The queued job uses the same list, inspect, pause, resume, and cancel controls as other download types.

The adapter uses EPSV passive mode first and falls back to PASV for IPv4 servers. It connects the data socket to the control connection's peer address and ignores the IP advertised by PASV. Binary transfers publish a destination only after the FTP server reports completion and the byte count matches `SIZE` when provided.

Pause or service shutdown keeps a private partial file. Dexo resumes with FTP `REST` only when `SIZE` and `MDTM` are available and still match the saved metadata and the local partial hash; otherwise it starts from zero. After an abrupt process exit, an unrecorded partial restarts from zero. FTP does not provide a content hash or a strong version identifier, so a server that replaces a file while preserving both size and modification time could still yield mixed bytes. Cancel removes the partial and metadata. Existing destination files are never replaced.

FTP transmits traffic without encryption. Dexo currently rejects URLs containing a username or password because URLs are stored in job history and shown by the CLI and UI. Authenticated FTP and FTPS require a separate credential storage and transport design before they can be supported safely.
