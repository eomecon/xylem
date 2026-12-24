// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"errors"
	"fmt"
	"runtime"

	"github.com/eomecon/xylem/internal/i18n"
)

// Stop / reload / restart act only on the local gateway recorded by
// `xylem gateway`. A missing file, a container record, a dead pid, or a
// command line that does not match is an error: no port scan, no signal to
// any other process, no container change.

var (
	signalStopFn   = signalStop
	signalReloadFn = signalReload
)

func recordedLocalRunning() bool {
	st, ok, err := readGatewayRun()
	if err != nil || !ok || st.Kind != kindLocal {
		return false
	}
	if !processStillAlive(st.PID) {
		return false
	}
	return processMatchesFn(st)
}

func matchedLocalGateway() (GatewayRun, error) {
	st, ok, err := readGatewayRun()
	if err != nil {
		return GatewayRun{}, err
	}
	if !ok {
		return GatewayRun{}, errors.New(i18n.T("gateway.no_record"))
	}
	if st.Kind != kindLocal {
		return GatewayRun{}, errors.New(i18n.T("gateway.not_local"))
	}
	if st.PID <= 1 || st.Addr == "" || !processStillAlive(st.PID) || !processMatchesFn(st) {
		return GatewayRun{}, errors.New(i18n.T("gateway.mismatch"))
	}
	return st, nil
}

// StopRecordedGateway stops the recorded local gateway and removes the state file.
func StopRecordedGateway() error {
	st, err := matchedLocalGateway()
	if err != nil {
		return err
	}
	if err := stopRecordedLocal(st); err != nil {
		return err
	}
	fmt.Fprintln(cliOut, i18n.Tf("gateway.stopped", st.PID))
	return nil
}

func stopRecordedLocal(st GatewayRun) error {
	port, err := PortFromAddr(st.Addr)
	if err != nil {
		return err
	}
	if err := signalStopFn(st.PID); err != nil {
		return err
	}
	if processStillAlive(st.PID) {
		return fmt.Errorf("process %d did not exit", st.PID)
	}
	if err := waitPortFree(port); err != nil {
		return err
	}
	return removeGatewayRun()
}

// ReloadRecordedGateway asks the recorded local gateway to re-read config.
// The command returns after the signal is sent; the gateway applies the file
// on its own. A bad file keeps the previous in-memory catalog.
func ReloadRecordedGateway() error {
	if runtime.GOOS == "windows" {
		return errors.New(i18n.T("gateway.reload_unsupported"))
	}
	st, err := matchedLocalGateway()
	if err != nil {
		return err
	}
	if err := signalReloadFn(st.PID); err != nil {
		if errors.Is(err, errReloadUnsupported) {
			return errors.New(i18n.T("gateway.reload_unsupported"))
		}
		return err
	}
	fmt.Fprintln(cliOut, i18n.Tf("gateway.reloaded", st.PID))
	return nil
}

// RestartRecordedGateway stops the recorded local gateway and starts it again
// on addr. An empty addr keeps the address stored in the state file. A gateway
// that is not running is not started.
func RestartRecordedGateway(addr string) error {
	st, err := matchedLocalGateway()
	if err != nil {
		return err
	}
	if addr == "" {
		addr = st.Addr
	}
	if err := stopRecordedLocal(st); err != nil {
		return err
	}
	return StartBackgroundGateway(addr)
}
