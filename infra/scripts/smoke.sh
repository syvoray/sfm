#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# End-to-end smoke test of the development stack. Usage: smoke.sh [--keep]
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
keep="${1:-}"
envfile="$(mktemp)"
importdir="$(mktemp -d)"
# What the steps download to read back, kept out of the import directory the containers mount.
scratch="$(mktemp -d)"
cat >"$envfile" <<EOF
SFM_POSTGRES_PASSWORD=smoke$RANDOM$RANDOM
SFM_HTTP_PORT=18080
SFM_METRICS_PORT=19090
SFM_SECRET_KEY=$(head -c 32 /dev/urandom | base64)
SFM_WORKER_METRICS_PORT=19091
SFM_IMPORT_DIR=$importdir
EOF
api="http://127.0.0.1:18080"
worker_metrics="http://127.0.0.1:19091"

dc() {
  docker compose -p sfm-smoke -f "$root/infra/compose/docker-compose.yml" -f "$root/infra/compose/docker-compose.fakeai.yml" \
    --env-file "$envfile" "$@"
}
finish() {
  if [ "$keep" != "--keep" ]; then dc down -v --remove-orphans >/dev/null 2>&1 || true; fi
  rm -rf "${envfile:?}" "${importdir:?}" "${scratch:?}"
}
trap finish EXIT
fail() { echo "SMOKE FAIL: $1" >&2; dc logs --tail 40 server worker >&2 || true; exit 1; }
status() { curl -s -o /dev/null -w '%{http_code}' "$1" || true; }
wait_status() { # url wanted seconds
  for _ in $(seq "$3"); do [ "$(status "$1")" = "$2" ] && return 0; sleep 1; done
  return 1
}
instance_id() { curl -fsS "$api/v1/server-info" | grep -oE '"instance_id":"[0-9a-f-]{36}"'; }

echo "1. stack starts and becomes healthy"
dc up -d --build --wait || fail "compose up"

echo "2. liveness"
[ "$(curl -fsS "$api/healthz")" = '{"status":"ok"}' ] || fail "/healthz body"

echo "3. readiness"
[ "$(status "$api/readyz")" = 200 ] || fail "/readyz is not 200"

echo "4. server-info"
curl -fsS "$api/v1/server-info" | grep -q '"api_version":"v1"' || fail "api_version"
first="$(instance_id)" || fail "instance_id is not a UUID"

echo "5. identity survives a restart"
if ! { dc restart server >/dev/null && wait_status "$api/readyz" 200 30; }; then fail "server did not come back"; fi
[ "$(instance_id)" = "$first" ] || fail "instance_id changed after restart"

echo "6. metrics on their own port only"
curl -fsS http://127.0.0.1:19090/metrics | grep -q '^sfm_build_info' || fail "metrics"
[ "$(status "$api/metrics")" = 404 ] || fail "/metrics must not be served on the API port"

echo "7. database down: not ready, still alive"
dc stop postgres >/dev/null
wait_status "$api/readyz" 503 15 || fail "/readyz did not turn 503"
curl -s "$api/readyz" | grep -q '"code":"not_ready"' || fail "/readyz problem code"
[ "$(status "$api/healthz")" = 200 ] || fail "/healthz must stay 200 without the database"

echo "8. database back: ready again without restarting the server"
dc start postgres >/dev/null
wait_status "$api/readyz" 200 30 || fail "/readyz did not recover"

# --- P02 part A. Later steps may use: $token (the admin's access token), $root_id, $folder_id, $file_id.
command -v jq >/dev/null || fail "jq is required"
authed() { curl -fsS -H "Authorization: Bearer $token" "$@"; }
code_of() { curl -s -o /dev/null -w '%{http_code}' "$@" || true; }
header_of() { tr -d '\r' | awk -v h="$1" 'tolower($1) == tolower(h) ":" { print $2 }'; }

echo "9. server-info announces files; setup is required"
curl -fsS "$api/v1/server-info" | jq -e '(.features | index("files")) != null and .limits.max_upload_bytes == 53687091200' >/dev/null \
  || fail "server-info features or limits"
curl -fsS "$api/v1/setup" | jq -e '.needed == true' >/dev/null || fail "setup status"

echo "10. first admin; a second setup is refused"
admin_email="admin@smoke.test"
admin_password="smoke-$RANDOM-$RANDOM-$RANDOM"
setup_body="{\"email\":\"$admin_email\",\"name\":\"Smoke\",\"password\":\"$admin_password\",\"device_name\":\"smoke\",\"platform\":\"cli\"}"
token="$(curl -fsS -H 'Content-Type: application/json' -d "$setup_body" "$api/v1/setup" | jq -r .access_token)"
[ -n "$token" ] && [ "$token" != null ] || fail "setup"
[ "$(code_of -H 'Content-Type: application/json' -d "$setup_body" "$api/v1/setup")" = 409 ] || fail "second setup"

echo "11. the token works and is required"
authed "$api/v1/me" | jq -e --arg e "$admin_email" '.email == $e and .role == "admin"' >/dev/null || fail "/v1/me"
[ "$(code_of "$api/v1/me")" = 401 ] || fail "/v1/me without a token"

echo "12. personal space"
root_id="$(authed "$api/v1/spaces" | jq -r '.items[0].root_id')"
[ -n "$root_id" ] && [ "$root_id" != null ] || fail "no personal space"

echo "13. folder"
folder_id="$(authed -H 'Content-Type: application/json' -d "{\"parent_id\":\"$root_id\",\"name\":\"Smoke\"}" "$api/v1/folders" | jq -r .id)"
[ -n "$folder_id" ] && [ "$folder_id" != null ] || fail "create folder"

echo "14. resumable upload"
content="smoke test content $RANDOM"
len=${#content}
meta="name $(printf 'smoke.txt' | base64),parent_id $(printf '%s' "$folder_id" | base64)"
loc="$(curl -fsS -o /dev/null -D - -X POST -H "Authorization: Bearer $token" -H 'Tus-Resumable: 1.0.0' \
  -H "Upload-Length: $len" -H "Upload-Metadata: $meta" "$api/v1/uploads" | header_of Location)"
[ -n "$loc" ] || fail "upload creation"
file_id="$(printf '%s' "$content" | curl -fsS -o /dev/null -D - -X PATCH -H 'Tus-Resumable: 1.0.0' -H 'Upload-Offset: 0' \
  -H 'Content-Type: application/offset+octet-stream' --data-binary @- "$api$loc" | header_of Sfm-File-Id)"
[ -n "$file_id" ] || fail "the upload did not become a file"

echo "15. retrying the finished upload returns the same file"
again="$(curl -fsS -o /dev/null -D - -X PATCH -H 'Tus-Resumable: 1.0.0' -H "Upload-Offset: $len" \
  -H 'Content-Type: application/offset+octet-stream' --data-binary '' "$api$loc" | header_of Sfm-File-Id)"
[ "$again" = "$file_id" ] || fail "retry gave '$again', want $file_id"

echo "16. signed content URL and Range"
content_url="$(authed "$api/v1/files/$file_id" | jq -r .content_url)"
[ "$(curl -fsS "$api$content_url")" = "$content" ] || fail "content through the signed URL"
[ "$(curl -fsS -H 'Range: bytes=0-4' "$api$content_url")" = "${content:0:5}" ] || fail "Range"

echo "17. content survives a restart (data volume)"
if ! { dc restart server >/dev/null && wait_status "$api/readyz" 200 30; }; then fail "server did not come back"; fi
[ "$(curl -fsS "$api$content_url")" = "$content" ] || fail "content lost after a restart"

echo "18. trash and restore"
[ "$(code_of -X DELETE -H "Authorization: Bearer $token" "$api/v1/nodes/$file_id")" = 204 ] || fail "trash"
authed "$api/v1/trash" | jq -e --arg id "$file_id" 'any(.items[]; .id == $id)' >/dev/null || fail "not in the trash"
authed -X POST "$api/v1/nodes/$file_id/restore" | jq -e '.trashed_at == null' >/dev/null || fail "restore"

echo "19. events stream"
events="$(mktemp)"
curl -sN -H "Authorization: Bearer $token" "$api/v1/events" >"$events" &
sse=$!
for _ in $(seq 20); do grep -q '^: connected' "$events" && break; sleep 0.5; done
authed -H 'Content-Type: application/json' -d "{\"parent_id\":\"$root_id\",\"name\":\"Events\"}" "$api/v1/folders" >/dev/null \
  || fail "folder for the events step"
for _ in $(seq 20); do grep -q '^event: node.changed' "$events" && break; sleep 0.5; done
kill "$sse" 2>/dev/null || true
grep -q '^event: node.changed' "$events" || { rm -f "$events"; fail "no node.changed event"; }
rm -f "$events"

echo "20. logout ends a session (another one: \$token stays valid for later steps)"
login_body="{\"email\":\"$admin_email\",\"password\":\"$admin_password\",\"device_name\":\"smoke-2\",\"platform\":\"cli\"}"
other="$(curl -fsS -H 'Content-Type: application/json' -d "$login_body" "$api/v1/auth/login" | jq -r .access_token)"
[ "$(code_of -X POST -H "Authorization: Bearer $other" "$api/v1/auth/logout")" = 204 ] || fail "logout"
[ "$(code_of -H "Authorization: Bearer $other" "$api/v1/me")" = 401 ] || fail "token still valid after logout"

# --- P02 part B: worker, probe, thumbnails and import ---
png_b64='iVBORw0KGgoAAAANSUhEUgAAAAgAAAAICAIAAABLbSncAAAAIklEQVR4nGL5z4AAjEgcJhgDHZAuwcLIgDD4PzE6SJcADABCKwQTznCFDQAAAABJRU5ErkJggg=='
pdf_b64='JVBERi0xLjQKMSAwIG9iago8PCAvVHlwZSAvQ2F0YWxvZyAvUGFnZXMgMiAwIFIgPj4KZW5kb2JqCjIgMCBvYmoKPDwgL1R5cGUgL1BhZ2VzIC9LaWRzIFs0IDAgUl0gL0NvdW50IDEgPj4KZW5kb2JqCjMgMCBvYmoKPDwgL1R5cGUgL0ZvbnQgL1N1YnR5cGUgL1R5cGUxIC9CYXNlRm9udCAvSGVsdmV0aWNhID4+CmVuZG9iago0IDAgb2JqCjw8IC9UeXBlIC9QYWdlIC9QYXJlbnQgMiAwIFIgL01lZGlhQm94IFswIDAgNjEyIDc5Ml0gL1Jlc291cmNlcyA8PCAvRm9udCA8PCAvRjEgMyAwIFIgPj4gPj4gL0NvbnRlbnRzIDUgMCBSID4+CmVuZG9iago1IDAgb2JqCjw8IC9MZW5ndGggNDIgPj4Kc3RyZWFtCkJUIC9GMSAyNCBUZiA3MiA3MDAgVGQgKFBhZ2UgMSBvZiAxKSBUaiBFVAplbmRzdHJlYW0KZW5kb2JqCjYgMCBvYmoKPDwgL1RpdGxlIChTbW9rZSkgL0F1dGhvciAoU0ZNKSAvQ3JlYXRpb25EYXRlIChEOjIwMjQwNTA2MDcwODA5WikgPj4KZW5kb2JqCnhyZWYKMCA3CjAwMDAwMDAwMDAgNjU1MzUgZiAKMDAwMDAwMDAwOSAwMDAwMCBuIAowMDAwMDAwMDU4IDAwMDAwIG4gCjAwMDAwMDAxMTUgMDAwMDAgbiAKMDAwMDAwMDE4NSAwMDAwMCBuIAowMDAwMDAwMzExIDAwMDAwIG4gCjAwMDAwMDA0MDMgMDAwMDAgbiAKdHJhaWxlcgo8PCAvU2l6ZSA3IC9Sb290IDEgMCBSIC9JbmZvIDYgMCBSID4+CnN0YXJ0eHJlZgo0ODcKJSVFT0YK'
import_smoke() { dc exec -T server sfm admin import /import/smoke --user "$admin_email" --into /Smoke; }
# The id of the live file called $2 among the files the probe classified as $1.
file_id() { authed "$api/v1/files?media_kind=$1" | jq -r --arg n "$2" '.items[] | select(.name == $n) | .id'; }
pipeline_ready() { authed "$api/v1/files/$1" | jq -e '.pipeline.status == "ready" and .pipeline.stages.probe.state == "done"' >/dev/null; }
thumbnail_type() { authed -o "$scratch/thumb.jpg" -w '%{content_type}' "$api/v1/files/$1/thumbnail?size=$2"; }

echo "21. the worker is healthy and serves its own metrics"
dc exec -T worker sfm healthcheck --metrics || fail "worker healthcheck"
[ "$(curl -fsS "$worker_metrics/healthz")" = '{"status":"ok"}' ] || fail "worker /healthz"
curl -fsS "$worker_metrics/metrics" | grep -q '^sfm_build_info' || fail "worker metrics"

echo "22. import a folder: the dry run first, junk ignored, the source untouched"
mkdir -p "$importdir/smoke"
printf '%s' "$png_b64" | base64 -d >"$importdir/smoke/sfm-smoke-picture.png"
printf '%s' "$pdf_b64" | base64 -d >"$importdir/smoke/sfm-smoke-document.pdf"
printf 'x' >"$importdir/smoke/.DS_Store"
chmod -R a+rX "$importdir"
before="$(ls -lR "$importdir/smoke")"
out="$(dc exec -T server sfm admin import /import/smoke --user "$admin_email" --into /Smoke --dry-run)" || fail "admin import --dry-run: $out"
[ "$out" = "would import 2 files, 793 bytes (document: 1, image: 1)" ] || fail "admin import --dry-run: $out"
out="$(import_smoke)" || fail "admin import: $out"
grep -q 'done: 2 imported, 0 skipped, 1 ignored, 0 failed' <<<"$out" || fail "admin import counts: $out"
[ "$(ls -lR "$importdir/smoke")" = "$before" ] || fail "the import changed its source"

echo "23. probe in the worker: media kind, pipeline ready, thumbnails of the picture and of the PDF"
pic="" pdf=""
for _ in $(seq 60); do
  pic="$(file_id image sfm-smoke-picture.png)" || pic=""
  pdf="$(file_id document sfm-smoke-document.pdf)" || pdf=""
  if [ -n "$pic" ] && [ -n "$pdf" ] && pipeline_ready "$pic" && pipeline_ready "$pdf"; then break; fi
  sleep 1
done
[ -n "$pic" ] || fail "the imported picture is not listed as an image"
[ -n "$pdf" ] || fail "the imported PDF is not listed as a document"
pipeline_ready "$pic" || fail "the pipeline of the picture is not ready"
pipeline_ready "$pdf" || fail "the pipeline of the PDF is not ready"
[ "$(thumbnail_type "$pic" 256)" = image/jpeg ] || fail "thumbnail of the picture"
[ "$(head -c 2 "$scratch/thumb.jpg" | od -An -tx1 | tr -d ' \n')" = ffd8 ] || fail "the thumbnail is not a JPEG"
[ "$(thumbnail_type "$pdf" 1024)" = image/jpeg ] || fail "thumbnail of the PDF"

echo "24. importing the same folder again changes nothing"
out="$(import_smoke)" || fail "second import: $out"
grep -q 'done: 0 imported, 2 skipped, 1 ignored, 0 failed' <<<"$out" || fail "second import counts: $out"
[ "$(authed "$api/v1/files?media_kind=image" | jq '[.items[] | select(.name | startswith("sfm-smoke-picture"))] | length')" = 1 ] \
  || fail "the second import duplicated the picture"

echo "25. the queue in the admin API and in the metrics"
authed "$api/v1/admin/queue" | jq -e '.kinds[] | select(.kind == "probe") | .done >= 2' >/dev/null || fail "admin queue"
curl -fsS "$worker_metrics/metrics" | grep -q '^sfm_job_attempts_total{kind="probe",outcome="done"}' || fail "worker job metrics"
curl -fsS http://127.0.0.1:19090/metrics | grep -q '^sfm_jobs{kind="probe",state="done"}' || fail "server queue metrics"

echo "26. AI: every role bound to the fake provider becomes available"
curl -fsS "$api/v1/server-info" | grep -q '"ai"' || fail "server-info does not list the ai feature"
ai_ok=""
for _ in $(seq 90); do
  ai_status="$(curl -fsS -H "Authorization: Bearer $token" "$api/v1/ai/status" || true)"
  if [ "$(printf '%s' "$ai_status" | grep -o '"available":true' | wc -l | tr -d ' ')" = 5 ]; then ai_ok=1; break; fi
  sleep 1
done
[ -n "$ai_ok" ] || fail "AI roles did not become available: $ai_status"

echo "27. AI: the administration answers and never returns a key"
ai_conns="$(curl -fsS -H "Authorization: Bearer $token" "$api/v1/admin/ai/connections")" || fail "AI connections"
printf '%s' "$ai_conns" | grep -q '"name":"fakeai"' || fail "the fakeai connection is missing"
if printf '%s' "$ai_conns" | grep -q 'api_key'; then fail "a connection exposes api_key"; fi
curl -fsS -H "Authorization: Bearer $token" "$api/v1/admin/ai/roles" | grep -q '"model_id"' || fail "AI roles are not bound"

echo "P03-1. local AI kit: every recipe renders for every GPU variant"
bash "$root/infra/models/scripts/validate-recipes.sh" >/dev/null || fail "infra/models recipes do not render"

# --- P05. Uses $token, $folder_id, $file_id (smoke.txt) and $content from P02 part A.
# upload_text <name> <ascii content>: a tus upload into $folder_id; prints the new file id.
upload_text() {
  local meta loc
  meta="name $(printf '%s' "$1" | base64),parent_id $(printf '%s' "$folder_id" | base64)"
  loc="$(curl -fsS -o /dev/null -D - -X POST -H "Authorization: Bearer $token" -H 'Tus-Resumable: 1.0.0' \
    -H "Upload-Length: ${#2}" -H "Upload-Metadata: $meta" "$api/v1/uploads" | header_of Location)"
  [ -n "$loc" ] || return 1
  printf '%s' "$2" | curl -fsS -o /dev/null -D - -X PATCH -H 'Tus-Resumable: 1.0.0' -H 'Upload-Offset: 0' \
    -H 'Content-Type: application/offset+octet-stream' --data-binary @- "$api$loc" | header_of Sfm-File-Id
}
# wait_file <id> <jq condition> <seconds>
wait_file() {
  for _ in $(seq 1 "$3"); do
    authed "$api/v1/files/$1" | jq -e "$2" >/dev/null 2>&1 && return 0
    sleep 1
  done
  return 1
}

echo "28. server-info announces ingestion and the voice note limit"
curl -fsS "$api/v1/server-info" | jq -e '(.features | index("ingestion")) != null' >/dev/null || fail "ingestion feature"
curl -fsS "$api/v1/server-info" | jq -e '.limits.note_max_duration_ms == 600000' >/dev/null || fail "note_max_duration_ms"

echo "29. smoke.txt is extracted, chunked and analysed"
wait_file "$file_id" '.pipeline.status == "ready" and .analysis != null' 120 || fail "the pipeline did not finish for smoke.txt"
authed "$api/v1/files/$file_id/text" | jq -e --arg c "$content" '.pages[0].text == $c' >/dev/null || fail "extracted text"

echo "30. an HTML file is read through Tika"
html_id="$(upload_text smoke.html "<html><body><h1>Tika smoke</h1><p>tika smoke paragraph</p></body></html>")"
[ -n "$html_id" ] || fail "html upload"
wait_file "$html_id" '.pipeline.status == "ready" or .pipeline.status == "partial"' 120 || fail "the pipeline did not finish for smoke.html"
authed "$api/v1/files/$html_id/text" | jq -e '.pages[0].text | contains("tika smoke paragraph")' >/dev/null || fail "Tika text"

echo "31. text note, counted on the file"
note_id="$(authed -H 'Content-Type: application/json' -d '{"text":"nota do smoke"}' "$api/v1/files/$file_id/notes" | jq -r .id)"
[ -n "$note_id" ] && [ "$note_id" != null ] || fail "create note"
authed "$api/v1/files/$file_id/notes" | jq -e --arg id "$note_id" 'any(.items[]; .id == $id)' >/dev/null || fail "list notes"
authed "$api/v1/files/$file_id" | jq -e '.notes_count == 1' >/dev/null || fail "notes_count"

echo "32. correction, reanalysis, the admin estimate and taxonomy"
authed -X PATCH -H 'Content-Type: application/json' -d '{"category":"finance"}' "$api/v1/files/$file_id/analysis" \
  | jq -e '.category == "finance" and (.user_fields | index("category")) != null' >/dev/null || fail "analysis correction"
[ "$(code_of -X POST -H "Authorization: Bearer $token" "$api/v1/files/$file_id/reanalyze")" = 202 ] || fail "reanalyze"
authed -H 'Content-Type: application/json' -d '{"dry_run":true}' "$api/v1/admin/reanalyze" \
  | jq -e '.files >= 2 and .calls == .files and .input_tokens > 0 and .queued == null' >/dev/null || fail "admin reanalyze estimate"
authed "$api/v1/taxonomy" | jq -e '.categories | length == 13' >/dev/null || fail "taxonomy"

search_query="content"  # a word of $content ("smoke test content <number>")
search_file="smoke.txt" # the file the P02 part A steps uploaded, id $file_id
p06_out="$scratch/p06.json"
p06_get() { curl -fsS -H "Authorization: Bearer $token" "$api$1"; }
p06_post() { curl -sS -o "$p06_out" -w '%{http_code}' -H "Authorization: Bearer $token" \
  -H 'Content-Type: application/json' -d "$2" "$api$1"; }
p06_wait() { local deadline=$((SECONDS + $1)); shift; until "$@"; do (( SECONDS < deadline )) || return 1; sleep 2; done; }
p06_found() {
  [ "$(p06_post /v1/search "{\"query\":\"$search_query\"}")" = 200 ] &&
    jq -e --arg id "$file_id" '[.hits[].file.id] | index($id) != null' "$p06_out" >/dev/null
}

echo "33. server-info announces search"
p06_get /v1/server-info | jq -e '.features | index("search") != null' >/dev/null || fail "search feature"

echo "34. search finds the uploaded file"
p06_wait 180 p06_found || fail "search did not find $search_file"

echo "35. suggestion by name"
p06_get "/v1/suggest?q=${search_file:0:4}" | jq -e --arg id "$file_id" '[.items[].id] | index($id) != null' >/dev/null ||
  fail "suggest did not offer $search_file"

echo "36. similar files: a copy of $search_file is its neighbour, the file itself never"
twin_id="$(upload_text smoke-twin.txt "$content")"
[ -n "$twin_id" ] || fail "upload of the copy of $search_file"
p06_similar() {
  p06_get "/v1/files/$file_id/similar" | jq -e --arg id "$file_id" --arg twin "$twin_id" \
    '[.hits[].file.id] as $ids | ($ids | index($twin)) != null and ($ids | index($id)) == null and all(.hits[]; .matches == [])' \
    >/dev/null
}
p06_wait 180 p06_similar || fail "similar files of $search_file did not offer its copy"

echo "37. sfm admin reindex rebuilds the index"
# A request that finds the first fill still running is satisfied by it: wait for the fill first.
p06_filled() { p06_get /v1/admin/index | jq -e '[.targets[] | select(.state == "active" and .filled)] | length == 1' >/dev/null; }
p06_wait 120 p06_filled || fail "the first fill of the index did not finish"
before=$(p06_get /v1/admin/index | jq -r '.targets[] | select(.state == "active") | .id')
dc exec -T server sfm admin reindex </dev/null || fail "sfm admin reindex"
p06_rebuilt() {
  p06_get /v1/admin/index | jq -e --arg old "$before" \
    '.state == "ready" and (.targets | length == 1) and .targets[0].id != $old' >/dev/null
}
p06_wait 300 p06_rebuilt || fail "the reindex did not finish"
p06_wait 60 p06_found || fail "search after the reindex"

echo "38. search answers 503 while Qdrant is down, suggestions keep working"
dc stop qdrant >/dev/null
code=$(p06_post /v1/search '{"query":"anything"}')
if [ "$code" != 503 ] || ! jq -e '.code == "index_unavailable"' "$p06_out" >/dev/null; then
  fail "search with Qdrant down: $code"
fi
p06_get "/v1/suggest?q=${search_file:0:4}" >/dev/null || fail "suggest with Qdrant down"
dc start qdrant >/dev/null
p06_wait 60 p06_found || fail "search after Qdrant came back"

ask_token="$token"           # P02 part A: the admin's access token
ask_question="$search_query" # P06: the query the search step finds the file with
ask_file="$search_file"      # P06: the name of the file the search step expects

echo "39. ask is announced"
curl -fsS "$api/v1/server-info" | jq -e '.features | index("ask") != null' >/dev/null ||
  fail "server-info does not list the ask feature"

echo "40. a question is answered from the indexed file, as server-sent events"
ask_out="$(curl -fsS -N --max-time 60 -X POST "$api/v1/ask" \
  -H "Authorization: Bearer $ask_token" -H 'Content-Type: application/json' \
  --data "$(jq -cn --arg q "$ask_question" '{question: $q}')")" || fail "POST /v1/ask"
ask_events="$(awk '/^event: /{printf "%s ", $2}' <<<"$ask_out")"
case "$ask_events" in
  "sources delta "*"done ") ;;
  *) fail "ask events out of order: $ask_events (last: $(grep '^data: ' <<<"$ask_out" | tail -1))" ;;
esac
# The first data line is the sources event. grep -m1 reads a here-string: no SIGPIPE under pipefail.
grep -m1 '^data: ' <<<"$ask_out" | cut -c7- | jq -e --arg f "$ask_file" 'any(.sources[]; .file_name == $f)' >/dev/null ||
  fail "ask: $ask_file is not among the sources"
grep -q '"outcome":"answered"' <<<"$ask_out" || fail "ask: the answer did not end in done"

echo "41. asking without a token is refused"
[ "$(curl -s -o /dev/null -w '%{http_code}' -X POST "$api/v1/ask" -H 'Content-Type: application/json' \
  --data '{"question":"x"}')" = 401 ] || fail "ask without a token must answer 401"

echo "42. the Dart API client of the apps against the stack (tokens, tus, content, events)"
command -v dart >/dev/null || fail "dart is required (install Flutter as apps/README.md says)"
( cd "$root/apps/shared/sfm_api" \
  && SFM_SMOKE_URL="$api" SFM_SMOKE_EMAIL="$admin_email" SFM_SMOKE_PASSWORD="$admin_password" \
     dart run tool/api_smoke.dart ) || fail "the Dart API client"

echo "43. the Dart client of the AI features against the stack (status, notes, voice notes, search, ask)"
command -v dart >/dev/null || fail "dart is required (install Flutter as apps/README.md says)"
( cd "$root/apps/shared/sfm_api" \
  && SFM_SMOKE_URL="$api" SFM_SMOKE_EMAIL="$admin_email" SFM_SMOKE_PASSWORD="$admin_password" \
     SFM_SMOKE_QUERY="$search_query" SFM_SMOKE_FILE="$search_file" \
     dart run tool/ai_smoke.dart ) || fail "the Dart client of the AI features"

echo "44. an upload URL is the upload's credential (the apps send no token in the background)"
meta="name $(printf 'credential.txt' | base64),parent_id $(printf '%s' "$folder_id" | base64)"
location="$(curl -fsS -o /dev/null -D - -X POST -H "Authorization: Bearer $token" -H 'Tus-Resumable: 1.0.0' \
  -H 'Upload-Length: 5' -H "Upload-Metadata: $meta" "$api/v1/uploads" | header_of Location)"
[ -n "$location" ] || fail "upload creation"
case "$location" in http*) ;; *) location="$api$location" ;; esac
code="$(curl -s -o /dev/null -w '%{http_code}' -I -H 'Tus-Resumable: 1.0.0' "$location")"
case "$code" in 200 | 204) ;; *) fail "HEAD of an upload URL without Authorization answered $code" ;; esac
headers="$(printf 'hello' | curl -fsS -D - -o /dev/null -X PATCH -H 'Tus-Resumable: 1.0.0' -H 'Upload-Offset: 0' \
  -H 'Content-Type: application/offset+octet-stream' --data-binary @- "$location" | tr -d '\r')" \
  || fail "PATCH of an upload URL without Authorization was refused"
grep -qi '^upload-offset: 5$' <<<"$headers" || fail "the PATCH did not finish the 5-byte upload"
grep -qi '^sfm-file-id: ..*' <<<"$headers" || fail "the final PATCH must name the created file in Sfm-File-Id"

echo "45. production profile: compose stack, proxy, backup and restore"
if [ "$keep" = --keep ]; then
  bash "$root/infra/scripts/smoke-prod.sh" --keep || fail "production profile"
else
  dc down -v --remove-orphans >/dev/null || fail "development smoke cleanup"
  bash "$root/infra/scripts/smoke-prod.sh" || fail "production profile"
fi

echo "SMOKE PASS"
