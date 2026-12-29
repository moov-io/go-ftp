## v0.4.5 (Released 2026-12-29)

BUG FIXES

- Walk returns the error when the server cannot list a directory during the walk. Before, Walk and ListFiles dropped that error and returned a partial result with no error. ([#89](https://github.com/moov-io/go-ftp/pull/89))
- Walk returns nil when the callback returns fs.SkipAll, as fs.WalkDirFunc documents. Before, Walk returned fs.SkipAll as an error. ([#89](https://github.com/moov-io/go-ftp/pull/89))
- Walk returns the error when it cannot return to the previous directory after the walk. If the walk also failed, Walk returns both errors. ([#89](https://github.com/moov-io/go-ftp/pull/89))
- MockClient.ListFiles matches the directory without regard to case, and returns the names with the case on disk, as the real client does. ([#89](https://github.com/moov-io/go-ftp/pull/89))

## v0.4.4 (Released 2026-12-22)

BUG FIXES

- Walk on a relative subdirectory returns the entries in that directory. Before, Walk("archive") returned an empty list and no error, because the client changed into the directory and then looked for the directory again below it. The returned paths now have the directory as a prefix, in the same style as Walk with an absolute path.
- UploadFile returns an error when contents is nil. Before, it stopped with a nil pointer panic. MockClient returns the same error.
- MockClient.ListFiles returns files only, and does not create a missing directory. MockClient.Walk returns paths with the directory as a prefix. The mock now matches the real client in these cases.
- Reader returns to the previous directory when it cannot retrieve the file. Before, a failed Reader of a file in a subdirectory left the connection in that subdirectory, so later calls with relative paths failed or read the wrong files.
- Walk no longer skips the rest of the walk when the callback returns fs.SkipDir while walking a directory other than ".". Before, every entry after the skipped directory was dropped. Now only the skipped directory is not processed.

BUILD

- chore(deps): update go toolchain directive to v1.27.5
- ci: use Dependabot for GitHub Actions updates
- ci: bump the zizmor reusable workflow pin
- build(deps): bump the github-actions group with 2 updates

## v0.4.3 (Released 2026-12-02)

BUG FIXES

- Delete treats a missing file as success when the 550 reply looks like not-found. The match is case-insensitive. The client looks for "no such file", "no such file or directory", "not found", and "does not exist". The client does not treat the generic current fsftp reply "File delete failed." as not-found, because goftp.io/server/v2 v2.0.3 uses that same text for every delete failure, including permission errors and "not a file". Those replies stay as errors. Delete of a missing file still succeeds when the server puts the cause in the 550 reply, including published fsftp v0.2.2.

BUILD

- Update the Go dependencies to their latest versions

## v0.4.2 (Released 2026-11-30)

This release uses implicit TLS whenever `TLSConfig` is set, even if `CAFile` is empty. If TLS cannot be established, the dial fails. The caller's `TLSConfig` is cloned.

BUG FIXES

- The client dials with TLS when `TLSConfig` is set, also when `CAFile` is empty. The client loads `CAFile` into `RootCAs` when the file is set. If TLS cannot be established, the dial fails. The client clones the `TLSConfig` that the caller gives, and does not change the original.

IMPROVEMENTS

- docs: document the test FTP server, add upload and download examples, and correct the Go version and links
- docs: move Open and Reader notes onto the Client interface
- test: skip network tests when -short is set or when the FTP server is not reachable
- fix: set File.ModTime and Stat from the server MDTM and SIZE replies
- fix: align MockClient with the real client for missing directories, missing files, and Walk
- docs: add CONTRIBUTING.md and record the v0.4.1 release

## v0.4.1 (Released 2026-11-23)

This release updates dependencies, the Go toolchain, and CI workflows. There are no API changes.

BUILD

- chore(deps): update the Go toolchain to 1.27.4
- chore(deps): update module golang.org/x/sync to v0.25.0
- chore(deps): update GitHub Actions workflows

## v0.4.0 (Released 2025-01-23)

This release of moov-io/go-ftp changes `Walk` to pass directories to `fs.WalkDirFunc`. Previous versions incorrectly mishandled `fs.SkipDir` and did not provide directories to callers.

IMPROVEMENTS

- feat(readme): add file upload example (#17)
- fix: respect SkipDir to bypass directories
- test: verify deleting missing files isn't an error

BUILD

- fix(deps): update module github.com/stretchr/testify to v1.10.0 (#18)
- chore(deps): update github/codeql-action action to v3
- chore(deps): update actions/setup-go action to v5
- chore(deps): update actions/checkout action to v4

## v0.3.2 (Released 2023-11-08)

IMPROVEMENTS

- fix: allow Reader to stream larger files
- test: verify .Open can be used concurrently
- test: verify clients reconnect if used after Close()

## v0.3.1 (Released 2023-08-28)

IMPROVEMENTS

- fix: check walker error before stat calls

## v0.3.0 (Released 2023-08-23)

IMPROVEMENTS

- fix: clarify ListFiles returns case intensive matches but returns server case
- test: add "list and read" checks

## v0.2.0 (Released 2023-08-15)

IMPROVEMENTS

- fix: return full paths which matches moov-io/go-sftp behavior

## v0.1.1 (Released 2023-08-14)

IMPROVEMENTS

- docs: mention that we're having issues with multiple open readers
- fix: implement ListFiles with Walk to avoid some error cases
- fix: treat forced-root paths the same as relative in ListFiles
- test: copy over tlsDialOption tests from achgateway

BUILD

- chore(deps): update moov/fsftp docker tag to v0.2.2
- fix(deps): update module github.com/stretchr/testify to v1.8.4

## v0.1.0 (Released 2023-08-08)

This is the initial release of code extracted from achgateway.
