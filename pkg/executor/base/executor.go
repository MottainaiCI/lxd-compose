/*
Copyright © 2020-2026 Daniele Rondina <geaaru@macaronios.org>
See AUTHORS and LICENSE for the license details and contributors.
*/
package base

import (
	"fmt"
	"os"
	"os/user"
	"path"

	helpers "github.com/MottainaiCI/lxd-compose/pkg/helpers"
)

type BaseExecutor struct {
	ConfigDir         string
	Endpoint          string
	Entrypoint        []string
	Ephemeral         bool
	ShowCmdsOutput    bool
	RuntimeCmdsOutput bool
	P2PMode           bool
	WaitSleep         int
	LocalDisable      bool
	LegacyApi         bool

	// InstanceType is the type of the instances created: InstanceTypeContainer
	// (default if empty) or InstanceTypeVM.
	InstanceType string
	// ForceStop stops the instances without waiting for their shutdown.
	ForceStop bool

	ExcludedRemotes []string

	Emitter LxdCExecutorEmitter
}

const (
	InstanceTypeContainer = "container"
	InstanceTypeVM        = "virtual-machine"

	// VMAgentTimeout is the max time in seconds for the boot of a virtual
	// machine and the start of its agent, needed to execute the commands and
	// to push the files.
	VMAgentTimeout = 180
)

// ParseInstanceType returns the type of instance of an option: container or an
// empty string, vm or virtual-machine.
func ParseInstanceType(t string) (string, error) {
	switch t {
	case "", InstanceTypeContainer:
		return InstanceTypeContainer, nil
	case "vm", InstanceTypeVM:
		return InstanceTypeVM, nil
	}
	return "", fmt.Errorf("invalid instance type %q: use container or vm", t)
}

// InstanceLabel returns the name to use on the messages for a type of instance,
// as option or as value of the server.
func InstanceLabel(t string) string {
	if t, err := ParseInstanceType(t); err == nil && t == InstanceTypeVM {
		return "virtual machine"
	}
	return "container"
}

type PurgeOpts struct {
	All         bool
	Fingerprint string
	Matches     []string
	NoAliases   bool
}

func NewBaseExecutor(endpoint, configdir string, entrypoint []string, ephemeral, showCmdsOutput, runtimeCmdsOutput bool) *BaseExecutor {
	return NewBaseExecutorWithEmitter(
		endpoint, configdir, entrypoint, ephemeral,
		showCmdsOutput, runtimeCmdsOutput, NewLxdCEmitter(),
	)
}

func NewBaseExecutorWithEmitter(endpoint, configdir string,
	entrypoint []string, ephemeral, showCmdsOutput,
	runtimeCmdsOutput bool, emitter LxdCExecutorEmitter) *BaseExecutor {
	return &BaseExecutor{
		ConfigDir:         configdir,
		Endpoint:          endpoint,
		Entrypoint:        entrypoint,
		Ephemeral:         ephemeral,
		ShowCmdsOutput:    showCmdsOutput,
		RuntimeCmdsOutput: runtimeCmdsOutput,
		WaitSleep:         1,
		Emitter:           emitter,
		P2PMode:           false,
		LocalDisable:      false,
		LegacyApi:         false,
		ExcludedRemotes:   []string{},
	}
}

func (e *BaseExecutor) GetEntrypoint() []string { return e.Entrypoint }

func (e *BaseExecutor) SetEntrypoint(ep []string) { e.Entrypoint = ep }

func (e *BaseExecutor) GetEmitter() LxdCExecutorEmitter        { return e.Emitter }
func (e *BaseExecutor) SetEmitter(emitter LxdCExecutorEmitter) { e.Emitter = emitter }
func (e *BaseExecutor) SetP2PMode(m bool)                      { e.P2PMode = m }
func (e *BaseExecutor) GetP2PMode() bool                       { return e.P2PMode }
func (e *BaseExecutor) SetLocalDisable(v bool)                 { e.LocalDisable = v }
func (e *BaseExecutor) GetLocalDisable() bool                  { return e.LocalDisable }
func (e *BaseExecutor) SetLegacyApi(a bool)                    { e.LegacyApi = a }
func (e *BaseExecutor) GetLegacyApi() bool                     { return e.LegacyApi }

// SetInstanceType defines the type of the next instances created.
func (e *BaseExecutor) SetInstanceType(t string) error {
	t, err := ParseInstanceType(t)
	if err == nil {
		e.InstanceType = t
	}
	return err
}

func (e *BaseExecutor) GetInstanceType() string {
	if e.InstanceType == "" {
		return InstanceTypeContainer
	}
	return e.InstanceType
}

// GetInstanceLabel returns the name of the type on the messages.
func (e *BaseExecutor) GetInstanceLabel() string { return InstanceLabel(e.InstanceType) }

func (e *BaseExecutor) IsVM() bool          { return e.InstanceType == InstanceTypeVM }
func (e *BaseExecutor) SetForceStop(v bool) { e.ForceStop = v }

func (e *BaseExecutor) AddRemote2Exclude(remote string) {
	isPresent := false
	for _, r := range e.ExcludedRemotes {
		if r == remote {
			isPresent = true
			break
		}
	}

	if !isPresent {
		e.ExcludedRemotes = append(e.ExcludedRemotes, remote)
	}
}

func (e *BaseExecutor) SetExcludedRemotes(remotes []string) {
	e.ExcludedRemotes = remotes
}

func (e *BaseExecutor) GetExcludedRemotes() []string {
	return e.ExcludedRemotes
}

func (e *BaseExecutor) IsRemoteExcluded(remote string) bool {
	if len(e.ExcludedRemotes) == 0 {
		return false
	}

	for _, r := range e.ExcludedRemotes {
		if r == remote {
			return true
		}
	}

	return false
}

func (e *BaseExecutor) GetLxcDefaultConfDir() (string, error) {
	// Code from LXD project
	var configDir string

	if os.Getenv("LXD_CONF") != "" {
		configDir = os.Getenv("LXD_CONF")
	} else if os.Getenv("INCUS_CONF") != "" {
		configDir = os.Getenv("INCUS_CONF")
	} else if os.Getenv("HOME") != "" {
		incusConfigDir := path.Join(
			os.Getenv("HOME"), ".config", "incus")

		if helpers.Exists(incusConfigDir) {
			configDir = incusConfigDir
		} else {
			configDir = path.Join(os.Getenv("HOME"), ".config", "lxc")
		}
	} else {
		user, err := user.Current()
		if err != nil {
			return "", err
		}

		incusConfigDir := path.Join(user.HomeDir, ".config", "incus")

		if helpers.Exists(incusConfigDir) {
			configDir = incusConfigDir
		} else {
			configDir = path.Join(user.HomeDir, ".config", "lxc")
		}
	}

	return configDir, nil
}
