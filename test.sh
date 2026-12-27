#!/usr/bin/env bash
# lighthouse-flow-go end-to-end test script
# Usage: ./test.sh [BASE_URL]
set -euo pipefail

BASE_URL="${1:-http://localhost:8081}"
TS=$(date +%s)   # unique suffix — prevents unique-name constraint failures on reruns
PASS=0
FAIL=0
declare -a FAILED_TESTS=()

# ── colors ────────────────────────────────────────────────────────────────────
GREEN='\033[0;32m'; RED='\033[0;31m'; YELLOW='\033[1;33m'
BLUE='\033[0;34m';  BOLD='\033[1m';   NC='\033[0m'

# ── helpers ───────────────────────────────────────────────────────────────────
section() { echo -e "\n${BOLD}${BLUE}══════ $1 ══════${NC}"; }

pass() { echo -e "  ${GREEN}✓ PASS${NC}  $1"; PASS=$((PASS + 1)); }
fail() { echo -e "  ${RED}✗ FAIL${NC}  $1"; FAIL=$((FAIL + 1)); FAILED_TESTS+=("$1"); }

assert_eq() {
    local label="$1" actual="$2" expected="$3"
    if [ "$actual" = "$expected" ]; then pass "$label → $actual"
    else fail "$label → got '$actual', want '$expected'"; fi
}

assert_gt() {
    local label="$1" actual="$2" min="$3"
    if [ "$actual" -gt "$min" ] 2>/dev/null; then pass "$label → $actual > $min"
    else fail "$label → got '$actual', want > $min"; fi
}

assert_contains() {
    local label="$1" haystack="$2" needle="$3"
    if echo "$haystack" | grep -q "$needle"; then pass "$label contains '$needle'"
    else fail "$label missing '$needle'"; fi
}

http_post() { curl -sf -X POST "$1" -H "Content-Type: application/json" -d "$2"; }
http_get()  { curl -sf "$1"; }

# poll_status wf_id expected timeout_secs → 0 if reached, 1 if timeout
poll_status() {
    local wf_id="$1" expected="$2" timeout="${3:-15}" i=0 status
    while [ "$i" -lt "$timeout" ]; do
        status=$(http_get "$BASE_URL/v1/workflow/workflow/$wf_id" \
                 | jq -r '.records[0].status' 2>/dev/null || echo "ERROR")
        [ "$status" = "$expected" ] && return 0
        sleep 1
        i=$((i + 1))
    done
    return 1
}

# wait_engine wf_id expected label [timeout]
wait_engine() {
    local wf_id="$1" expected="$2" label="$3" timeout="${4:-15}"
    echo -e "  ${YELLOW}⏳ waiting${NC} $label (wf=$wf_id want=$expected timeout=${timeout}s)..."
    if poll_status "$wf_id" "$expected" "$timeout"; then
        pass "$label → reached $expected"
    else
        local actual
        actual=$(http_get "$BASE_URL/v1/workflow/workflow/$wf_id" \
                 | jq -r '.records[0].status' 2>/dev/null || echo "UNREACHABLE")
        fail "$label → timeout after ${timeout}s, last status=$actual"
    fi
}

# ── preflight ─────────────────────────────────────────────────────────────────
echo -e "${BOLD}lighthouse-flow-go test suite${NC}  (run-id: $TS)"
echo -e "Target: ${YELLOW}$BASE_URL${NC}"

command -v jq &>/dev/null || { echo -e "${RED}ERROR: jq required — brew install jq${NC}"; exit 1; }
curl -sf "$BASE_URL/health" &>/dev/null || { echo -e "${RED}ERROR: server not reachable — make run${NC}"; exit 1; }
echo -e "${GREEN}Server is up.${NC}"

# ════════════════════════════════════════════════════════════════════════════
section "1 · Health"
# ════════════════════════════════════════════════════════════════════════════

assert_eq "GET /health" "$(curl -sf "$BASE_URL/health")" "OK"

# ════════════════════════════════════════════════════════════════════════════
section "2 · CRUD — Event"
# ════════════════════════════════════════════════════════════════════════════

EVENT=$(http_post "$BASE_URL/v1/workflow/event" \
  "{\"name\":\"crud-event-$TS\",\"event_type\":\"test\",\"identified_info\":\"test-site-001\",\"validated_data\":\"{\\\"site_id\\\":\\\"NYC-001\\\",\\\"env\\\":\\\"staging\\\"}\"}")
EVENT_ID=$(echo "$EVENT" | jq -r '.id')

assert_gt "POST /event → id"          "$EVENT_ID" 0
assert_eq "POST /event → event_type"  "$(echo "$EVENT" | jq -r '.event_type')" "test"

GET_EVENT=$(http_get "$BASE_URL/v1/workflow/event/$EVENT_ID")
assert_eq "GET /event/{id} → id"             "$(echo "$GET_EVENT" | jq -r '.records[0].id')"              "$EVENT_ID"
assert_eq "GET /event/{id} → identified_info" "$(echo "$GET_EVENT" | jq -r '.records[0].identified_info')" "test-site-001"

assert_gt "GET /event → count" "$(http_get "$BASE_URL/v1/workflow/event" | jq -r '.count')" 0

# ════════════════════════════════════════════════════════════════════════════
section "3 · CRUD — EventTemplate"
# ════════════════════════════════════════════════════════════════════════════

ET=$(http_post "$BASE_URL/v1/workflow/event-template" \
  "{\"name\":\"crud-et-$TS\",\"description\":\"test\",\"naming_template\":\"t-{s}-$TS\",\"identified_info_template\":\"{s}-$TS\",\"data_schema\":\"{}\"}")
ET_ID=$(echo "$ET" | jq -r '.id')

assert_gt "POST /event-template → id"   "$ET_ID" 0
assert_eq "POST /event-template → name" "$(echo "$ET" | jq -r '.name')" "crud-et-$TS"

assert_eq "GET /event-template/{id} → id" \
  "$(http_get "$BASE_URL/v1/workflow/event-template/$ET_ID" | jq -r '.records[0].id')" "$ET_ID"

# ════════════════════════════════════════════════════════════════════════════
section "4 · CRUD — Node"
# ════════════════════════════════════════════════════════════════════════════

NODE=$(http_post "$BASE_URL/v1/workflow/node" \
  "{\"action\":\"test-$TS\",\"input_schema\":\"{}\",\"output_schema\":\"{\\\"status\\\":\\\"string\\\"}\"}")
NODE_ID=$(echo "$NODE" | jq -r '.id')

assert_gt "POST /node → id"     "$NODE_ID" 0
assert_eq "POST /node → action" "$(echo "$NODE" | jq -r '.action')" "test-$TS"

assert_eq "GET /node/{id} → action" \
  "$(http_get "$BASE_URL/v1/workflow/node/$NODE_ID" | jq -r '.records[0].action')" "test-$TS"

# ════════════════════════════════════════════════════════════════════════════
section "5 · CRUD — WorkflowTemplate"
# ════════════════════════════════════════════════════════════════════════════

TPL=$(http_post "$BASE_URL/v1/workflow/workflow-template" \
  "{\"name\":\"crud-tpl-$TS\",\"first_node_name\":\"step1\",\"invoke_by\":\"test\",\
\"nodes\":\"{\\\"step1\\\":{\\\"action\\\":\\\"noop\\\",\\\"input_schema\\\":{},\\\"output_schema\\\":{}}}\",\
\"connections\":\"{\\\"step1\\\":{\\\"input_expressions\\\":{},\\\"condition_branches\\\":[{\\\"condition\\\":\\\"\\\",\\\"next\\\":\\\"GOOD_END\\\"}]}}\",\
\"stage_nodes_relations\":\"{}\",\"hidden_inputs_and_outputs\":\"{}\"}")
TPL_ID=$(echo "$TPL" | jq -r '.id')

assert_gt "POST /workflow-template → id"              "$TPL_ID" 0
assert_eq "POST /workflow-template → first_node_name" "$(echo "$TPL" | jq -r '.first_node_name')" "step1"

assert_eq "GET /workflow-template/{id} → id" \
  "$(http_get "$BASE_URL/v1/workflow/workflow-template/$TPL_ID" | jq -r '.records[0].id')" "$TPL_ID"

# ════════════════════════════════════════════════════════════════════════════
section "6 · CRUD — Workflow (new POST endpoint)"
# ════════════════════════════════════════════════════════════════════════════

WF=$(http_post "$BASE_URL/v1/workflow/workflow" \
  "{\"event_id\":$EVENT_ID,\"flow_template_id\":$TPL_ID}")
WF_ID=$(echo "$WF" | jq -r '.id')

assert_gt "POST /workflow → id"       "$WF_ID" 0
assert_eq "POST /workflow → status"   "$(echo "$WF" | jq -r '.status')"   "READY"
assert_eq "POST /workflow → event_id" "$(echo "$WF" | jq -r '.event_id')" "$EVENT_ID"

assert_eq "GET /workflow/{id} → id" \
  "$(http_get "$BASE_URL/v1/workflow/workflow/$WF_ID" | jq -r '.records[0].id')" "$WF_ID"

# ════════════════════════════════════════════════════════════════════════════
section "7 · Engine — Single-Node Noop (READY → GOOD_END)"
# ════════════════════════════════════════════════════════════════════════════

TPL1=$(http_post "$BASE_URL/v1/workflow/workflow-template" \
  "{\"name\":\"eng-noop-1-$TS\",\"first_node_name\":\"step1\",\"invoke_by\":\"test\",\
\"nodes\":\"{\\\"step1\\\":{\\\"action\\\":\\\"noop\\\",\\\"input_schema\\\":{},\\\"output_schema\\\":{}}}\",\
\"connections\":\"{\\\"step1\\\":{\\\"input_expressions\\\":{},\\\"condition_branches\\\":[{\\\"condition\\\":\\\"\\\",\\\"next\\\":\\\"GOOD_END\\\"}]}}\",\
\"stage_nodes_relations\":\"{}\",\"hidden_inputs_and_outputs\":\"{}\"}")
TPL1_ID=$(echo "$TPL1" | jq -r '.id')

EV1=$(http_post "$BASE_URL/v1/workflow/event" \
  "{\"name\":\"eng-ev-1-$TS\",\"event_type\":\"test\",\"validated_data\":\"{}\"}")
EV1_ID=$(echo "$EV1" | jq -r '.id')

WF1=$(http_post "$BASE_URL/v1/workflow/workflow" \
  "{\"event_id\":$EV1_ID,\"flow_template_id\":$TPL1_ID}")
WF1_ID=$(echo "$WF1" | jq -r '.id')

wait_engine "$WF1_ID" "GOOD_END" "single-node noop" 15

CHAINS1=$(http_get "$BASE_URL/v1/workflow/workflow/$WF1_ID" | jq -r '.records[0].chains')
assert_eq "chains[0].node_name" "$(echo "$CHAINS1" | jq -r '.[0].node_name')" "step1"
assert_eq "chains[0].status"    "$(echo "$CHAINS1" | jq -r '.[0].status')"    "DONE"
assert_eq "chains[0].next"      "$(echo "$CHAINS1" | jq -r '.[0].next')"      "GOOD_END"

# ════════════════════════════════════════════════════════════════════════════
section "8 · Engine — Multi-Node Noop (step1 → step2 → GOOD_END)"
# ════════════════════════════════════════════════════════════════════════════

TPL2=$(http_post "$BASE_URL/v1/workflow/workflow-template" \
  "{\"name\":\"eng-noop-2-$TS\",\"first_node_name\":\"step1\",\"invoke_by\":\"test\",\
\"nodes\":\"{\\\"step1\\\":{\\\"action\\\":\\\"noop\\\",\\\"input_schema\\\":{},\\\"output_schema\\\":{}},\\\"step2\\\":{\\\"action\\\":\\\"noop\\\",\\\"input_schema\\\":{},\\\"output_schema\\\":{}}}\",\
\"connections\":\"{\\\"step1\\\":{\\\"input_expressions\\\":{},\\\"condition_branches\\\":[{\\\"condition\\\":\\\"\\\",\\\"next\\\":\\\"step2\\\"}]},\\\"step2\\\":{\\\"input_expressions\\\":{},\\\"condition_branches\\\":[{\\\"condition\\\":\\\"\\\",\\\"next\\\":\\\"GOOD_END\\\"}]}}\",\
\"stage_nodes_relations\":\"{}\",\"hidden_inputs_and_outputs\":\"{}\"}")
TPL2_ID=$(echo "$TPL2" | jq -r '.id')

EV2=$(http_post "$BASE_URL/v1/workflow/event" \
  "{\"name\":\"eng-ev-2-$TS\",\"event_type\":\"test\",\"validated_data\":\"{}\"}")
EV2_ID=$(echo "$EV2" | jq -r '.id')

WF2=$(http_post "$BASE_URL/v1/workflow/workflow" \
  "{\"event_id\":$EV2_ID,\"flow_template_id\":$TPL2_ID}")
WF2_ID=$(echo "$WF2" | jq -r '.id')

wait_engine "$WF2_ID" "GOOD_END" "two-node noop" 15

CHAINS2=$(http_get "$BASE_URL/v1/workflow/workflow/$WF2_ID" | jq -r '.records[0].chains')
assert_eq "chains length = 2"          "$(echo "$CHAINS2" | jq 'length')"          "2"
assert_eq "chains[0].node_name = step1" "$(echo "$CHAINS2" | jq -r '.[0].node_name')" "step1"
assert_eq "chains[1].node_name = step2" "$(echo "$CHAINS2" | jq -r '.[1].node_name')" "step2"
assert_eq "chains[1].next = GOOD_END"   "$(echo "$CHAINS2" | jq -r '.[1].next')"      "GOOD_END"

# ════════════════════════════════════════════════════════════════════════════
section "9 · Engine — Formula Resolver (\$Event.data)"
# ════════════════════════════════════════════════════════════════════════════

_NODES9='{"read_event":{"action":"noop","input_schema":{},"output_schema":{}}}'
_CONNS9='{"read_event":{"input_expressions":{"site":"{{$Event.data[\"site_id\"]}}","env":"{{$Event.data[\"env\"]}}"},"condition_branches":[{"condition":"","next":"GOOD_END"}]}}'
TPL3=$(http_post "$BASE_URL/v1/workflow/workflow-template" \
  "$(jq -n --arg name "eng-formula-$TS" --arg nodes "$_NODES9" --arg conns "$_CONNS9" \
     '{name:$name,first_node_name:"read_event",invoke_by:"test",nodes:$nodes,connections:$conns,stage_nodes_relations:"{}",hidden_inputs_and_outputs:"{}"}')")
TPL3_ID=$(echo "$TPL3" | jq -r '.id')

EV3=$(http_post "$BASE_URL/v1/workflow/event" \
  "{\"name\":\"eng-ev-3-$TS\",\"event_type\":\"test\",\"validated_data\":\"{\\\"site_id\\\":\\\"NYC-001\\\",\\\"env\\\":\\\"staging\\\"}\"}")
EV3_ID=$(echo "$EV3" | jq -r '.id')

WF3=$(http_post "$BASE_URL/v1/workflow/workflow" \
  "{\"event_id\":$EV3_ID,\"flow_template_id\":$TPL3_ID}")
WF3_ID=$(echo "$WF3" | jq -r '.id')

wait_engine "$WF3_ID" "GOOD_END" "formula \$Event.data" 15

CHAINS3=$(http_get "$BASE_URL/v1/workflow/workflow/$WF3_ID" | jq -r '.records[0].chains')
assert_eq "chains[0].inputs.site = NYC-001" "$(echo "$CHAINS3" | jq -r '.[0].inputs.site')" "NYC-001"
assert_eq "chains[0].inputs.env = staging"  "$(echo "$CHAINS3" | jq -r '.[0].inputs.env')"  "staging"

# ════════════════════════════════════════════════════════════════════════════
section "10 · Engine — Conditional Branch (noop→ok → GOOD_END)"
# ════════════════════════════════════════════════════════════════════════════

_NODES10='{"check":{"action":"noop","input_schema":{},"output_schema":{}}}'
_CONNS10='{"check":{"input_expressions":{},"condition_branches":[{"condition":"{{$Node[\"check\"].output.status}} == \"ok\"","next":"GOOD_END"},{"condition":"","next":"BAD_END"}]}}'
TPL4=$(http_post "$BASE_URL/v1/workflow/workflow-template" \
  "$(jq -n --arg name "eng-branch-$TS" --arg nodes "$_NODES10" --arg conns "$_CONNS10" \
     '{name:$name,first_node_name:"check",invoke_by:"test",nodes:$nodes,connections:$conns,stage_nodes_relations:"{}",hidden_inputs_and_outputs:"{}"}')")
TPL4_ID=$(echo "$TPL4" | jq -r '.id')

EV4=$(http_post "$BASE_URL/v1/workflow/event" \
  "{\"name\":\"eng-ev-4-$TS\",\"event_type\":\"test\",\"validated_data\":\"{}\"}")
EV4_ID=$(echo "$EV4" | jq -r '.id')

WF4=$(http_post "$BASE_URL/v1/workflow/workflow" \
  "{\"event_id\":$EV4_ID,\"flow_template_id\":$TPL4_ID}")
WF4_ID=$(echo "$WF4" | jq -r '.id')

wait_engine "$WF4_ID" "GOOD_END" "conditional branch → GOOD_END" 15

# ════════════════════════════════════════════════════════════════════════════
section "11 · Engine — Unconditional BAD_END"
# ════════════════════════════════════════════════════════════════════════════

TPL5=$(http_post "$BASE_URL/v1/workflow/workflow-template" \
  "{\"name\":\"eng-bad-end-$TS\",\"first_node_name\":\"step1\",\"invoke_by\":\"test\",\
\"nodes\":\"{\\\"step1\\\":{\\\"action\\\":\\\"noop\\\",\\\"input_schema\\\":{},\\\"output_schema\\\":{}}}\",\
\"connections\":\"{\\\"step1\\\":{\\\"input_expressions\\\":{},\\\"condition_branches\\\":[{\\\"condition\\\":\\\"\\\",\\\"next\\\":\\\"BAD_END\\\"}]}}\",\
\"stage_nodes_relations\":\"{}\",\"hidden_inputs_and_outputs\":\"{}\"}")
TPL5_ID=$(echo "$TPL5" | jq -r '.id')

EV5=$(http_post "$BASE_URL/v1/workflow/event" \
  "{\"name\":\"eng-ev-5-$TS\",\"event_type\":\"test\",\"validated_data\":\"{}\"}")
EV5_ID=$(echo "$EV5" | jq -r '.id')

WF5=$(http_post "$BASE_URL/v1/workflow/workflow" \
  "{\"event_id\":$EV5_ID,\"flow_template_id\":$TPL5_ID}")
WF5_ID=$(echo "$WF5" | jq -r '.id')

wait_engine "$WF5_ID" "BAD_END" "unconditional BAD_END" 15

# ════════════════════════════════════════════════════════════════════════════
section "12 · Engine — \$Node Output Chaining (step2 reads step1.output)"
# ════════════════════════════════════════════════════════════════════════════

_NODES12='{"step1":{"action":"noop","input_schema":{},"output_schema":{}},"step2":{"action":"noop","input_schema":{},"output_schema":{}}}'
_CONNS12='{"step1":{"input_expressions":{},"condition_branches":[{"condition":"","next":"step2"}]},"step2":{"input_expressions":{"prev_status":"{{$Node[\"step1\"].output.status}}"},"condition_branches":[{"condition":"","next":"GOOD_END"}]}}'
TPL6=$(http_post "$BASE_URL/v1/workflow/workflow-template" \
  "$(jq -n --arg name "eng-chain-$TS" --arg nodes "$_NODES12" --arg conns "$_CONNS12" \
     '{name:$name,first_node_name:"step1",invoke_by:"test",nodes:$nodes,connections:$conns,stage_nodes_relations:"{}",hidden_inputs_and_outputs:"{}"}')")
TPL6_ID=$(echo "$TPL6" | jq -r '.id')

EV6=$(http_post "$BASE_URL/v1/workflow/event" \
  "{\"name\":\"eng-ev-6-$TS\",\"event_type\":\"test\",\"validated_data\":\"{}\"}")
EV6_ID=$(echo "$EV6" | jq -r '.id')

WF6=$(http_post "$BASE_URL/v1/workflow/workflow" \
  "{\"event_id\":$EV6_ID,\"flow_template_id\":$TPL6_ID}")
WF6_ID=$(echo "$WF6" | jq -r '.id')

wait_engine "$WF6_ID" "GOOD_END" "\$Node output chaining" 15

CHAINS6=$(http_get "$BASE_URL/v1/workflow/workflow/$WF6_ID" | jq -r '.records[0].chains')
assert_eq "chains[1].inputs.prev_status = ok" \
  "$(echo "$CHAINS6" | jq -r '.[1].inputs.prev_status')" "ok"

# ════════════════════════════════════════════════════════════════════════════
section "13 · CRUD — NodeOperation"
# ════════════════════════════════════════════════════════════════════════════

NO=$(http_post "$BASE_URL/v1/workflow/node-operation" \
  "{\"workflow_id\":$WF1_ID,\"node_index\":0,\"operation\":\"approve\",\"operator\":\"test-user\"}")
NO_ID=$(echo "$NO" | jq -r '.id')

assert_gt "POST /node-operation → id"        "$NO_ID" 0
assert_eq "POST /node-operation → operation" "$(echo "$NO" | jq -r '.operation')" "approve"
assert_eq "POST /node-operation → operator"  "$(echo "$NO" | jq -r '.operator')"  "test-user"

assert_gt "GET /node-operation?workflow_id → count" \
  "$(http_get "$BASE_URL/v1/workflow/node-operation?workflow_id=$WF1_ID" | jq -r '.count')" 0

assert_eq "GET /node-operation/{id} → id" \
  "$(http_get "$BASE_URL/v1/workflow/node-operation/$NO_ID" | jq -r '.records[0].id')" "$NO_ID"

# ════════════════════════════════════════════════════════════════════════════
section "14 · Metrics Endpoint"
# ════════════════════════════════════════════════════════════════════════════

assert_contains "GET /metrics" "$(curl -sf "$BASE_URL/metrics")" "go_goroutines"

# ════════════════════════════════════════════════════════════════════════════
# Summary
# ════════════════════════════════════════════════════════════════════════════
echo ""
echo -e "${BOLD}══════ Results ══════${NC}"
echo -e "  ${GREEN}PASS: $PASS${NC}"
echo -e "  ${RED}FAIL: $FAIL${NC}"

if [ "${#FAILED_TESTS[@]}" -gt 0 ]; then
    echo -e "\n${RED}Failed:${NC}"
    for t in "${FAILED_TESTS[@]}"; do echo -e "  ${RED}✗${NC} $t"; done
    exit 1
else
    echo -e "\n${GREEN}All tests passed.${NC}"
    exit 0
fi
