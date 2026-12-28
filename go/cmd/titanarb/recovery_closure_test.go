package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/titanarb/titanarb-go/internal/config"
	"github.com/titanarb/titanarb-go/internal/execution"
)

// These fixed, synthetic signature components have no private key. The
// fixture attaches them to exercise journal identity recovery without signing
// a transaction or contacting a submission service.
type recoveryFixture struct {
	path    string
	pending []byte
	accept  bool
	nonce   *uint64
}

func (f *recoveryFixture) Validate(context.Context, execution.PlanSpec, string) error { return nil }
func (f *recoveryFixture) Simulate(_ context.Context, _ execution.PlanSpec, tx *types.Transaction) error {
	if f.nonce != nil {
		*f.nonce = tx.Nonce()
		return errors.New("stop before signing")
	}
	return nil
}
func (f *recoveryFixture) Sign(_ context.Context, tx *types.Transaction) (*types.Transaction, error) {
	sig := make([]byte, 65)
	r, _ := hex.DecodeString("79be667ef9dcbbac55a06295ce870b07029bfcdb2dce28d959f2815b16f81798")
	copy(sig[:32], r)
	sig[63] = 1
	return tx.WithSignature(types.LatestSignerForChainID(tx.ChainId()), sig)
}
func (f *recoveryFixture) PendingNonce(context.Context, int64, common.Address) (uint64, error) {
	return 7, nil
}
func (f *recoveryFixture) Submit(_ context.Context, raw []byte) (common.Hash, error) {
	var tx types.Transaction
	if err := tx.UnmarshalBinary(raw); err != nil {
		return common.Hash{}, err
	}
	var err error
	f.pending, err = os.ReadFile(f.path)
	if err != nil {
		return common.Hash{}, err
	}
	if !f.accept {
		return common.Hash{}, context.DeadlineExceeded
	}
	return tx.Hash(), nil
}

type fixtureReceipt struct{ path string }

func (v fixtureReceipt) VerifyReceipt(_ context.Context, i execution.Intent) (execution.Settlement, error) {
	raw, err := os.ReadFile(v.path + ".receipt")
	if err != nil {
		return execution.Settlement{}, errors.New("fixture receipt unavailable")
	}
	var receipt execution.Settlement
	if json.Unmarshal(raw, &receipt) != nil {
		return receipt, errors.New("invalid fixture receipt")
	}
	return receipt, nil
}

func seedRecoveryFixture(t *testing.T, path string, chain int64, state execution.IntentState) execution.Intent {
	t.Helper()
	now := time.Now().UTC()
	asset, other, adapter := fixtureAddress(1), fixtureAddress(2), fixtureAddress(3)
	req := execution.Request{Asset: asset, Amount: big.NewInt(100), Deadline: big.NewInt(now.Add(time.Hour).Unix()),
		MinProfit: big.NewInt(20), Steps: []execution.SwapStep{
			{Adapter: adapter, TokenIn: asset, TokenOut: other, AmountOutMinimum: big.NewInt(1)},
			{Adapter: adapter, TokenIn: other, TokenOut: asset, AmountOutMinimum: big.NewInt(1)}}}
	data, err := req.Calldata()
	if err != nil {
		t.Fatal(err)
	}
	to := fixtureAddress(4)
	unsigned := types.NewTx(&types.DynamicFeeTx{ChainID: big.NewInt(chain), Nonce: 7, To: &to,
		Value: new(big.Int), Gas: 100, GasFeeCap: big.NewInt(10), GasTipCap: big.NewInt(1), Data: data})
	f := &recoveryFixture{path: path}
	synthetic, err := f.Sign(context.Background(), unsigned)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := types.Sender(types.LatestSignerForChainID(big.NewInt(chain)), synthetic)
	if err != nil {
		t.Fatal(err)
	}
	limits := execution.RiskLimits{Version: fixtureHash(1), MaxBorrow: map[common.Address]*big.Int{asset: big.NewInt(1000000)},
		MaxGas: big.NewInt(2000), MaxLoss: big.NewInt(5000), MaxInflight: 3, MaxFailures: 2}
	spec := execution.PlanSpec{Chain: chain, Signer: signer, Destination: to, Funding: asset, Aave: fixtureAddress(5),
		Candidate: fixtureHash(11), Route: fixtureHash(12), Block: fixtureHash(13), Deployment: fixtureHash(14),
		EconomicFrame: fixtureHash(15), RiskVersion: limits.Version, GasVersion: fixtureHash(16),
		FundingProof: fixtureHash(17), QuoteProof: fixtureHash(18), BlockNumber: 10, Generation: 1,
		Created: now, Expires: now.Add(time.Hour), Trace: "offline recovery fixture", Gas: 100,
		FeeCap: big.NewInt(10), TipCap: big.NewInt(1), MaxLoss: big.NewInt(1000),
		Expected: big.NewInt(100), Conservative: big.NewInt(90), Required: big.NewInt(10), Request: req}
	plan, err := execution.NewPlan(spec)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	l, err := execution.OpenLifecycle(path, chain, signer, limits)
	if err != nil {
		t.Fatal(err)
	}
	f.accept = state == execution.Submitted
	intent, execErr := l.Execute(context.Background(), plan, f, f, f, f)
	if state == execution.Submitted && execErr != nil || state != execution.Submitted && execErr == nil {
		t.Fatal("unexpected synthetic submission result", execErr)
	}
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	if state == execution.SubmissionPending {
		// The captured journal was synced before the mock submission returned.
		if err = os.WriteFile(path, f.pending, 0600); err != nil {
			t.Fatal(err)
		}
		intent.State = execution.SubmissionPending
	} else if intent.State != state {
		t.Fatal("wrong synthetic state", intent.State)
	}
	if err = os.WriteFile(path+".signer", []byte(signer.Hex()), 0600); err != nil {
		t.Fatal(err)
	}
	return intent
}

func TestM05SyntheticRecoveryFixtures(t *testing.T) {
	for _, state := range []execution.IntentState{execution.SubmissionPending, execution.SubmissionUnknown, execution.Submitted} {
		t.Run(string(state), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "intent.json")
			i := seedRecoveryFixture(t, path, 42161, state)
			if i.Hash == (common.Hash{}) || i.Reserved == "0" || i.Nonce != 7 {
				t.Fatal("missing durable identity")
			}
			signerRaw, err := os.ReadFile(path + ".signer")
			if err != nil {
				t.Fatal(err)
			}
			signer := common.HexToAddress(string(signerRaw))
			limits := execution.RiskLimits{Version: fixtureHash(1), MaxBorrow: map[common.Address]*big.Int{fixtureAddress(1): big.NewInt(1000000)},
				MaxGas: big.NewInt(2000), MaxLoss: big.NewInt(5000), MaxInflight: 3, MaxFailures: 2}
			l, err := execution.OpenLifecycle(path, 42161, signer, limits)
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			plan, err := l.RecoverPlan(i.ID)
			if err != nil {
				t.Fatal(err)
			}
			var nonce uint64
			f := &recoveryFixture{path: path, nonce: &nonce}
			if _, err = l.Execute(context.Background(), plan, f, f, f, f); err == nil || nonce != 0 {
				t.Fatal("duplicate intent was admitted")
			}
			spec := plan.Spec()
			spec.Candidate = fixtureHash(111)
			other, err := execution.NewPlan(spec)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = l.Execute(context.Background(), other, f, f, f, f); err == nil || nonce != 8 {
				t.Fatal("unresolved nonce was not preserved", nonce, err)
			}
			got, ok := l.Intent(i.ID)
			if !ok || got.Hash != i.Hash || got.Reserved != i.Reserved {
				t.Fatal("reservation changed")
			}
		})
	}
}

// The child uses the actual bundle entry point with offline-only services.
// The parent terminates this process while its journals remain unresolved.
func TestM05RecoveryDaemonChild(t *testing.T) {
	path := os.Getenv("TITANARB_M05_RECOVERY_BUNDLE")
	if path == "" {
		t.Skip("offline subprocess helper")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var bundle struct {
		Chains []bundleEntry `json:"chains"`
	}
	if json.Unmarshal(raw, &bundle) != nil {
		t.Fatal("invalid fixture bundle")
	}
	var profiles []config.RuntimeConfig
	for _, entry := range bundle.Chains {
		raw, err = os.ReadFile(entry.Profile)
		if err != nil {
			t.Fatal(err)
		}
		p, err := config.ParseRuntimeConfig(raw)
		if err != nil {
			t.Fatal(err)
		}
		profiles = append(profiles, p)
	}
	ctx := context.Background()
	services := qualifiedServices(t, ctx, bundle.Chains, profiles, func(int64) bool { return false })
	if err = runRuntimeBundleControlled(ctx, path, os.Stdin, os.Stdout, services); err != nil {
		t.Fatal(err)
	}
}

func testRecoveryClosure(t *testing.T, dir, bundle string, entries []bundleEntry, profiles []config.RuntimeConfig, advance func()) {
	t.Helper()
	var intents []execution.Intent
	states := []execution.IntentState{execution.SubmissionPending, execution.SubmissionUnknown, execution.Submitted}
	for i := range entries {
		intents = append(intents, seedRecoveryFixture(t, filepath.Join(entries[i].Directory, "intent.json"), profiles[i].Chain.ChainID, states[i]))
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	start := func() (*exec.Cmd, *json.Encoder, *json.Decoder) {
		t.Helper()
		cmd := exec.CommandContext(ctx, exe, "-test.run=^TestM05RecoveryDaemonChild$")
		cmd.Env = append(os.Environ(), "TITANARB_M05_RECOVERY_BUNDLE="+bundle)
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		log, err := os.CreateTemp(dir, "recovery-child-*.log")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = log.Close() })
		cmd.Stderr = log
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		return cmd, json.NewEncoder(in), json.NewDecoder(out)
	}
	command := func(enc *json.Encoder, dec *json.Decoder, chain int64, op string) map[string]json.RawMessage {
		t.Helper()
		if err := enc.Encode(map[string]any{"chain": chain, "operation": op, "token": "fixture"}); err != nil {
			t.Fatal(err)
		}
		var reply map[string]json.RawMessage
		if err := dec.Decode(&reply); err != nil || string(reply["ok"]) != "true" {
			t.Fatal("control failed", op, err)
		}
		return reply
	}
	stop := func(cmd *exec.Cmd) {
		t.Helper()
		if err := cmd.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		_ = cmd.Wait()
	}
	cmd, enc, dec := start()
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	ready := func() {
		t.Helper()
		deadline := time.Now().Add(45 * time.Second)
		for time.Now().Before(deadline) {
			all := true
			for _, p := range profiles {
				if err := enc.Encode(map[string]any{"chain": p.Chain.ChainID, "operation": "inspect", "token": "fixture"}); err != nil {
					t.Fatal(err)
				}
				var r map[string]json.RawMessage
				if err := dec.Decode(&r); err != nil {
					t.Fatal(err)
				}
				all = all && string(r["ok"]) == "true"
			}
			if all {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Fatal("recovery runtimes did not initialize")
	}
	ready()
	command(enc, dec, profiles[1].Chain.ChainID, "stop")
	command(enc, dec, 0, "global_stop")
	stop(cmd)
	cmd, enc, dec = start()
	ready()
	reply := command(enc, dec, 0, "global_inspect")
	var inspection struct {
		Inspection struct {
			Status struct{ Stopped bool }
			Chains map[int64]struct{ Paused bool }
		}
	}
	if json.Unmarshal(reply["config"], &inspection) != nil || !inspection.Inspection.Status.Stopped ||
		!inspection.Inspection.Chains[profiles[1].Chain.ChainID].Paused {
		t.Fatal("stop latches lost on crash")
	}
	command(enc, dec, 0, "global_resume")
	reply = command(enc, dec, 0, "global_inspect")
	if json.Unmarshal(reply["config"], &inspection) != nil || inspection.Inspection.Status.Stopped ||
		!inspection.Inspection.Chains[profiles[1].Chain.ChainID].Paused {
		t.Fatal("global resume cleared scoped latch")
	}
	// All incomplete receipts must retain their reservations. Make only the
	// third chain's independently supplied canonical receipt available.
	for i, intent := range intents {
		raw, err := os.ReadFile(filepath.Join(entries[i].Directory, "intent.json"))
		if err != nil {
			t.Fatal(err)
		}
		var envelope struct{ Payload json.RawMessage }
		var payload struct {
			Intents map[common.Hash]execution.Intent
		}
		if json.Unmarshal(raw, &envelope) != nil || json.Unmarshal(envelope.Payload, &payload) != nil {
			t.Fatal("invalid recovered journal")
		}
		got, ok := payload.Intents[intent.ID]
		if !ok || got.Hash != intent.Hash || got.Nonce != intent.Nonce || got.Reserved != intent.Reserved ||
			got.State == execution.Reconciled {
			t.Fatal("unresolved identity or reservation lost", i)
		}
		rawTx, e := hex.DecodeString(got.Raw)
		var tx types.Transaction
		if e != nil || tx.UnmarshalBinary(rawTx) != nil || tx.Hash() != intent.Hash || tx.Nonce() != intent.Nonce ||
			tx.ChainId().Cmp(big.NewInt(profiles[i].Chain.ChainID)) != 0 {
			t.Fatal("signed fixture identity lost", i)
		}
	}
	marker := filepath.Join(entries[2].Directory, "intent.json.receipt")
	i := intents[2]
	receipt := execution.Settlement{Hash: i.Hash, Block: fixtureHash(99), Candidate: i.Candidate, Chain: profiles[2].Chain.ChainID,
		Nonce: i.Nonce, Number: 12, Destination: i.Spec.Destination, Canonical: true, Confirmed: true, Success: true,
		ExecutionEvent: true, NativeCost: big.NewInt(10), RealizedProfit: big.NewInt(20), LossWei: new(big.Int)}
	rawReceipt, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if err = os.WriteFile(marker, rawReceipt, 0600); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(40 * time.Second)
	var first common.Hash
	for time.Now().Before(deadline) && ctx.Err() == nil {
		reply = command(enc, dec, 0, "global_inspect")
		var view struct {
			Recommendations []struct {
				Chain int64
				ID    common.Hash
			}
		}
		if json.Unmarshal(reply["config"], &view) != nil {
			t.Fatal("invalid inspection")
		}
		if len(view.Recommendations) == 1 && view.Recommendations[0].Chain == profiles[2].Chain.ChainID {
			if first == (common.Hash{}) {
				first = view.Recommendations[0].ID
				advance()
				continue
			}
			if view.Recommendations[0].ID == first {
				time.Sleep(250 * time.Millisecond)
				continue
			}
			t.Logf("canonical fixture recovery to eligible planning: %v", time.Since(started))
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatal(fmt.Sprintf("healthy chain did not resume after canonical reconciliation: %v", ctx.Err()))
}
