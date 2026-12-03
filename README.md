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
