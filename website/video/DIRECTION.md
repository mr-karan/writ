# Direction: "Four steps"

**Revision 2026-12-02:** the detective story ("Who changed this?") left most viewers unsure what Writ is. It used terms it never explained (plan, apply, drift, stale, superseded, token) and packed eight features into 40 s. This script says what OpenTofu does, then walks through Writ's four steps, and gives policy the most time.

Target 60.0 s at 30 fps. The final length follows the recorded narration and never passes 61.8 s. Master 1920x1080, cut 1080x1080. alice narrates, and the burned-in captions match the narration word for word, because X autoplays muted.

## 1. Logline and style

**Logline.** At 2 a.m. production changed and nobody knows who did it. alice, an infra engineer, explains that OpenTofu changes the cloud from code, and that anyone could run it from a laptop with no review. Now the team uses Writ, which runs OpenTofu in four steps: plan, check, approve, change. At 2 a.m. the next time, alice knows who changed it and goes back to sleep.

**Plain words.** Each term is explained once, the first time it is used: OpenTofu ("reads our code and changes our cloud") and a plan ("the exact list of changes"). No other jargon is spoken.

**Two palettes, one room.** Noir from S1 to S3 and in S14. Warm from S4, when the lights come on.

| | Noir | Warm |
| --- | --- | --- |
| Background | `#0d1020` | `#f6f4ec` |
| Ink and paper | `#e8e8e2` | `#1b1d2e` |
| Light | `#b8770f` lamp pool | `#ecb233` ochre |
| Red string and stamps | `#c8372d` | `#c8372d` |
| Approved, finished steps | none | `#1b6b4c` |

**Type.** Captions in Bricolage Grotesque 700. The step bar, tags and labels in Special Elite caps. Terminals, Rego source and the install command in IBM Plex Mono. Control UI captures stay as captured.

**Step bar.** Four tabs across the top from S4 to S10: 1 PLAN, 2 CHECK, 3 APPROVE, 4 CHANGE. The current step is ochre, finished steps are green. S11 to S13 carry a paper tag instead.

**Characters.** alice (they/them) narrates and never lip-syncs. bob appears in S9 and in a polaroid in S13. The rig in `character.js` solves each arm from shoulder to wrist, keeps the hand on the sleeve, and bends the elbow away from the body.

## 2. Shots and voiceover

Before S4 every prop is drawn. From S5 every terminal line, page and source line is real, read from the files in section 4. All lines are Puck. `vo/lines.tsv` holds each line's text and direction.

| Shot | VO | Words (also the caption) | What we see | Real artefact |
| --- | --- | --- | --- | --- |
| S1 | VO01 | 2 a.m. Production changed, and nobody knows who did it. | Dark room, rain, clock 2:07, bob's texts buzz the phone. | None |
| S2 | VO02 | OpenTofu reads our code and changes our cloud. | A `main.tf` card, an arrow labelled OpenTofu, a cloud whose servers light up. | None |
| S3 | VO03 | But anyone could run it from a laptop. Nobody reviewed it. | Polaroid "APPLIED FROM: A LAPTOP", sticky note "REVIEWS: 0". | None |
| S4 | VO04 | So now we use Writ. It runs OpenTofu for the whole team, on our own server. | Lights on, a Writ sign, the step bar fills in. | None |
| S5 | VO05 | Step one. I push code. Writ shows the plan: the exact list of changes. | Step 1. The first commit's plan, then the plan page's `(sensitive)` value, "SECRETS STAY HIDDEN". | `witness.txt`, `witness-plan-pending.webp` |
| S6 | VO06 | Step two. Writ checks the plan against our rules, written in Rego. | Step 2. The Policies summary, then the source of `deny_rsa`. | `witness-policies.webp`, `examples/policy/tls.rego` |
| S7 | VO07 | No small keys. No deletes in prod. No replacing protected keys. | Three DENIED stamps: the 2048-bit key, then the tidy-up plan's delete and replace denials and its file-mode warning. | `witness.txt` |
| S8 | VO08 | If a plan breaks a rule, nobody can approve it. | `Policy: denied, so this plan cannot be approved or applied.` over a scroll through all 31 rules. | `witness.txt`, `witness-policies.webp` |
| S9 | VO09 | Step three. A teammate approves the plan. I can't approve my own. | Step 3. alice's refused approval, then bob's approval. bob leans in. | `witness.txt` |
| S10 | VO10 | Step four. Writ makes exactly the changes in that plan. | Step 4. The apply, then the plan page's stepper turning green. | `witness.txt`, `witness-plan-applied.webp` |
| S11 | VO11 | Someone changes a server by hand? Writ finds it. | Tag "DRIFT CHECKS". The drift alert and table. | `../public/ui` showcase captures |
| S12 | VO12 | AI coding agents can ask for a plan. They can't approve or apply it. | Tag "FOR AI AGENTS: PLAN, NEVER APPLY". The add command and the tool names. | `docs/agents/agents.md`, `witness-mcp.txt` |
| S13 | VO13 | And Writ records who did what. | Tag "AUDIT LOG". Three audit rows pinned to the board. | `witness-audit.webp` |
| S14 | VO14 | 2 a.m. again? I know who changed it. Back to sleep. | Dark room, clock 2:07, alice checks the phone and dozes off. | None |
| S15 | none | | End card: Writ mark, "Review every infrastructure change before it happens.", the install command. | `README.md` |

**Voice.** Puck, with the base style in `vo.sh`: warm, clear and friendly, a little comic timing, not an announcer.

## 3. Sound

`stakeout.ogg` plays under S1 to S3 and ends 0.4 s before the lights. `witness.ogg` starts on its first downbeat with the lights at S4, loses whole bars from the middle so its closing hit lands on the end card, and ducks 9 dB under speech. Foley follows `cues.json`: buzzes in S1 and S14, a stamp on each denial, ticks as the step bar fills, a buzzer on alice's refused approval, a chime on bob's approval and on the end card.

## 4. Capture

`capture-witness.sh` runs one local Writ build on loopback with one dev-only approval rule and every rule in `examples/policy` as one mandatory set. The transcript and screenshots in `shots/` come from that run:

1. alice plans a 2048-bit key: denied by `deny_rsa`.
2. alice commits a 4096-bit key and saves P1, which bob approves.
3. alice commits a rename and saves P2. Writ refuses to apply P1 and refuses alice's own approval of P2.
4. bob approves P2 and alice applies it.
5. alice commits a change that deletes `terraform_data.name`, replaces `tls_private_key.key` and adds a 0777 `local_file`. Writ denies the plan with `deny_delete` and `deny_replace` and warns with `warn_file_permission`.

The window rule in the set denies prod applies from 09:00 to 16:00 Asia/Kolkata on weekdays, so the script refuses to run then.

## 5. Risks

| Risk | Fallback |
| --- | --- |
| The cut runs past 61.8 s. | Retake the longest line with a faster direction, or shorten VO04 or VO12. |
| A recapture moves page layouts. | Recheck the crop coordinates in `reel.js` against both contact sheets. |
| A line reads flat. | Rewrite its direction in `vo/lines.tsv` and retake only that line. |
