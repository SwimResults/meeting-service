# meeting-service

- Meetings and base information (+ event logo and color, etc.)
- live links and contents
- ?dashboard layout
- ?provides Files (protocols, report, starting list...)

## Meeting creation and review

Managers create meetings (`POST /meeting`, `POST /meeting/iteration/:id`); admins approve them
(`PUT /meeting/approval/:id`). A new meeting is `PENDING` and only visible to admins, its managers and service-key
callers until it is approved. An admin can revoke the approval at any time (`REJECTED`, with a note). Routes,
permissions and schemas: `swimresults-api/specs/meeting.yaml`.

Iteration numbers are optional: without an `iteration` field in the body, a new meeting gets the series' highest
iteration + 1, or none if no meeting of the series is numbered; `"iteration": 0` means no number.

On creation the service creates the Keycloak group `/manager/events/<meet_id>` (attributes `meeting`,
`sr_created_by`) and adds the creator; the `manager` client scope puts the group name into the token `events`
claim. Deleting a meeting removes that group again (groups created by hand are kept).

| Env | |
|---|---|
| `SR_KEYCLOAK_URL` | e.g. `https://auth.swimresults.de` |
| `SR_KEYCLOAK_REALM` | `swimresults` |
| `SR_KEYCLOAK_CLIENT_ID` | confidential client with a service account, e.g. `meeting-service-admin` (realm-management roles `manage-users`, `view-users`, `query-groups`) |
| `SR_KEYCLOAK_CLIENT_SECRET` | its secret (never commit it) |

Without them the service runs as before, but meeting creation answers `503`.

## Meeting settings

Versioned settings documents per meeting and kind (collection `meeting_settings`, unique on `(meeting, kind)`), e.g.
the Manager's start list rules (`lineup-rules`) and display profiles (`display`). The service stores `data` (any JSON
object, ≤ 8 MB) as an opaque string and never interprets it. Only admins and the meeting's managers (and service-key
callers) can read or write them.

| Route | |
|---|---|
| `GET /meeting/meet/:meet_id/settings` | `[{kind, version, updated_at, updated_by}]`, without `data` (for polling) |
| `GET /meeting/meet/:meet_id/settings/:kind` | the document; `404` if none |
| `PUT /meeting/meet/:meet_id/settings/:kind` | body `{version, data}` with the version the client last saw (`0` = new) → stored document with `version + 1`; otherwise `409 {message, current}` |
| `DELETE /meeting/meet/:meet_id/settings/:kind` | `204`; `404` if none |

`kind` matches `^[a-z0-9-]{1,40}$`; `updated_by` is the token's user id (`service` for service-key calls).
`SR_TEST_MONGO_URI=mongodb://localhost:27017 go test ./service/` also runs the store test against a real MongoDB.

## Files of a meeting

`file` records are the meeting's file list in the apps (`GET /file/meeting/list/:meet_id`, public: records with
`in_file_list`). A record points at a file on the download server (`path`, served by the DownloadPage at
`https://download.swimresults.de<path>`) or at an external `url` (the apps prefer `url`). `name` is a translation key
in the apps (`MEETING_INFO`, `START_LIST`, `RESULTS_LIST`, …); any other name is shown as written (WebApplication).
`existing = false` lists the file greyed out ("announced, not available yet").

The meeting's organisers manage the list in the ManagerApplication through these routes (permission `meeting`: admins
and the meeting's managers; the file must belong to the meeting):

| Route | |
|---|---|
| `GET /file/meet/:meet_id` | all files of the meeting, also those not in the list |
| `POST /file/meet/:meet_id` | create a record (JSON `StorageFile`; id, meeting and `downloads` are set by the service) |
| `PUT /file/meet/:meet_id/:id` | change name, path, url, extension, `in_file_list`, `hidden`, `existing`, `ordering`; `downloads` and `added_at` stay |
| `DELETE /file/meet/:meet_id/:id` | delete the record and its uploaded file, `204` |
| `POST /file/meet/:meet_id/:id/upload` | multipart field `file` (≤ 50 MB): store it, set `path`, `extension`, `existing = true` and clear `url` |

Uploaded files are stored by the **DownloadPage** (the only service with the files volume), so this service needs
no volume and can run on any host: it checks permission, type (allowlist: documents, dsv6/7/8, dsv8z, lef, lxf, zip,
images; HTML content rejected whatever the extension), size and name, then sends the file to the DownloadPage's
internal store (`PUT|DELETE _internal/files.php`, service key). Files land at `/uploads/<meet_id>/<id>/<name>`; the
name is reduced to `[A-Za-z0-9._-]` (umlauts transliterated) so it works unencoded in every app. A new upload
replaces the record's previous one; files from SFTP or imports are never touched.

| Env | |
|---|---|
| `SR_MEETING_DOWNLOAD_URL` | the DownloadPage on the internal network, e.g. `http://sr_web_productive_download/` |
| `SR_SERVICE_KEY` | sent to the DownloadPage (must be one of its `SR_UPLOAD_KEYS`) |

Without them the upload route answers `503`; a DownloadPage that can't be reached gives `502`. Everything else works.

The public reads (`GET /file...`) and `POST /file/increment` (DownloadPage, service key) are unchanged. The old
`POST|PUT /file` and `DELETE /file/:id` (any manager, any meeting) are removed.

## Endpoints

    [GIN-debug] GET    /meeting                  --> github.com/swimresults/meeting-service/controller.getMeetings (3 handlers)
    [GIN-debug] GET    /meeting/:id              --> github.com/swimresults/meeting-service/controller.getMeeting (3 handlers)
    [GIN-debug] GET    /meeting/meet/:meet_id    --> github.com/swimresults/meeting-service/controller.getMeetingByMeetId (3 handlers)
    [GIN-debug] GET    /meeting/between/:date_start/:date_end --> github.com/swimresults/meeting-service/controller.getMeetingWithDateBetween (3 handlers)
    [GIN-debug] DELETE /meeting/:id              --> github.com/swimresults/meeting-service/controller.removeMeeting (3 handlers)
    [GIN-debug] POST   /meeting                  --> github.com/swimresults/meeting-service/controller.addMeeting (3 handlers)
    [GIN-debug] PUT    /meeting                  --> github.com/swimresults/meeting-service/controller.updateMeeting (3 handlers)
    [GIN-debug] GET    /meeting/manage           --> github.com/swimresults/meeting-service/controller.getManageableMeetings (3 handlers)
    [GIN-debug] POST   /meeting/iteration/:id    --> github.com/swimresults/meeting-service/controller.addMeetingIteration (3 handlers)
    [GIN-debug] PUT    /meeting/approval/:id     --> github.com/swimresults/meeting-service/controller.setMeetingApproval (3 handlers)
    [GIN-debug] GET    /meeting_series           --> github.com/swimresults/meeting-service/controller.getMeetingSeries (3 handlers)
    [GIN-debug] GET    /meeting_series/:id       --> github.com/swimresults/meeting-service/controller.getMeetingSeriesById (3 handlers)
    [GIN-debug] DELETE /meeting_series/:id       --> github.com/swimresults/meeting-service/controller.removeMeetingSeries (3 handlers)
    [GIN-debug] POST   /meeting_series           --> github.com/swimresults/meeting-service/controller.addMeetingSeries (3 handlers)
    [GIN-debug] PUT    /meeting_series           --> github.com/swimresults/meeting-service/controller.updateMeetingSeries (3 handlers)
    [GIN-debug] GET    /location                 --> github.com/swimresults/meeting-service/controller.getLocations (3 handlers)
    [GIN-debug] GET    /location/:id             --> github.com/swimresults/meeting-service/controller.getLocation (3 handlers)
    [GIN-debug] POST   /location                 --> github.com/swimresults/meeting-service/controller.addLocation (3 handlers)
    [GIN-debug] PUT    /location                 --> github.com/swimresults/meeting-service/controller.updateLocation (3 handlers)
    [GIN-debug] DELETE /location/:id             --> github.com/swimresults/meeting-service/controller.removeLocation (3 handlers)
    [GIN-debug] GET    /style                    --> github.com/swimresults/meeting-service/controller.getStyles (3 handlers)
    [GIN-debug] GET    /style/:id                --> github.com/swimresults/meeting-service/controller.getStyle (3 handlers)
    [GIN-debug] GET    /style/name/:name         --> github.com/swimresults/meeting-service/controller.getStyleByName (3 handlers)
    [GIN-debug] DELETE /style/:id                --> github.com/swimresults/meeting-service/controller.removeStyle (3 handlers)
    [GIN-debug] POST   /style                    --> github.com/swimresults/meeting-service/controller.addStyle (3 handlers)
    [GIN-debug] PUT    /style                    --> github.com/swimresults/meeting-service/controller.updateStyle (3 handlers)
    [GIN-debug] GET    /event                    --> github.com/swimresults/meeting-service/controller.getEvents (3 handlers)
    [GIN-debug] GET    /event/:id                --> github.com/swimresults/meeting-service/controller.getEvent (3 handlers)
    [GIN-debug] GET    /event/meet/:meet_id      --> github.com/swimresults/meeting-service/controller.getEventsByMeetId (3 handlers)
    [GIN-debug] GET    /event/meet/:meet_id/parts --> github.com/swimresults/meeting-service/controller.getEventsAsPartsByMeetId (3 handlers)
    [GIN-debug] GET    /event/meet/:meet_id/event/:event_id --> github.com/swimresults/meeting-service/controller.getEventByMeetingAndNumber (3 handlers)
    [GIN-debug] GET    /event/meet/:meet_id/event/:event_id/livetiming --> github.com/swimresults/meeting-service/controller.getEventByMeetingAndNumberForLivetiming (3 handlers)
    [GIN-debug] POST   /event                    --> github.com/swimresults/meeting-service/controller.addEvent (3 handlers)
    [GIN-debug] POST   /event/import             --> github.com/swimresults/meeting-service/controller.importEvent (3 handlers)
    [GIN-debug] POST   /event/meet/:meet_id/event/:event_id/certification --> github.com/swimresults/meeting-service/controller.updateEventCertification (3 handlers)
    [GIN-debug] DELETE /event/:id                --> github.com/swimresults/meeting-service/controller.removeEvent (3 handlers)
    [GIN-debug] PUT    /event                    --> github.com/swimresults/meeting-service/controller.updateEvent (3 handlers)
    [GIN-debug] GET    /file                     --> github.com/swimresults/meeting-service/controller.getFiles (3 handlers)
    [GIN-debug] GET    /file/:id                 --> github.com/swimresults/meeting-service/controller.getFile (3 handlers)
    [GIN-debug] GET    /file/meeting/list/:meeting --> github.com/swimresults/meeting-service/controller.getFileListByMeeting (3 handlers)
    [GIN-debug] GET    /file/meeting/:meeting/name/:name --> github.com/swimresults/meeting-service/controller.getFileByNameAndMeeting (3 handlers)
    [GIN-debug] DELETE /file/:id                 --> github.com/swimresults/meeting-service/controller.removeFile (3 handlers)
    [GIN-debug] POST   /file                     --> github.com/swimresults/meeting-service/controller.addFile (3 handlers)
    [GIN-debug] POST   /file/increment           --> github.com/swimresults/meeting-service/controller.incrementDownloads (3 handlers)
    [GIN-debug] PUT    /file                     --> github.com/swimresults/meeting-service/controller.updateFile (3 handlers)
    [GIN-debug] GET    /age_group                --> github.com/swimresults/meeting-service/controller.getAgeGroups (3 handlers)
    [GIN-debug] GET    /age_group/:id            --> github.com/swimresults/meeting-service/controller.getAgeGroup (3 handlers)
    [GIN-debug] GET    /age_group/meet/:meet_id  --> github.com/swimresults/meeting-service/controller.getAgeGroupsByMeeting (3 handlers)
    [GIN-debug] GET    /age_group/meet/:meet_id/event/:event_id --> github.com/swimresults/meeting-service/controller.getAgeGroupByMeetingAndEvent (3 handlers)
    [GIN-debug] POST   /age_group                --> github.com/swimresults/meeting-service/controller.addAgeGroup (3 handlers)
    [GIN-debug] POST   /age_group/import         --> github.com/swimresults/meeting-service/controller.importAgeGroup (3 handlers)
    [GIN-debug] DELETE /age_group/:id            --> github.com/swimresults/meeting-service/controller.removeAgeGroup (3 handlers)
    [GIN-debug] PUT    /age_group                --> github.com/swimresults/meeting-service/controller.updateAgeGroup (3 handlers)
    [GIN-debug] GET    /actuator                 --> github.com/swimresults/meeting-service/controller.actuator (3 handlers)

© Copyright 2022-2025 - SwimResults & Konrad Weiß
