/*
Copyright © 2020-2026 Daniele Rondina <geaaru@macaronios.org>
See AUTHORS and LICENSE for the license details and contributors.
*/
package incus

import (
	"errors"
	"strings"
	"testing"

	base "github.com/MottainaiCI/lxd-compose/pkg/executor/base"

	incus "github.com/lxc/incus/v7/client"
	incus_api "github.com/lxc/incus/v7/shared/api"
)

var errStop = errors.New("request received")

// fakeServer implements only the methods used by the tests.
type fakeServer struct {
	incus.InstanceServer
	vm        bool
	imageType string
	instance  string
	processes []int64
	status    incus_api.StatusCode
	req       incus_api.InstancesPost
	calls     int
}

func (f *fakeServer) HasExtension(n string) bool { return f.vm && n == "virtual-machines" }

func (f *fakeServer) GetImage(string) (*incus_api.Image, string, error) {
	return &incus_api.Image{Type: f.imageType}, "", nil
}

func (f *fakeServer) CreateInstanceFromImage(_ incus.ImageServer, _ incus_api.Image,
	req incus_api.InstancesPost) (incus.RemoteOperation, error) {
	f.req = req
	return nil, errStop
}

func (f *fakeServer) GetInstance(string) (*incus_api.Instance, string, error) {
	return &incus_api.Instance{Type: f.instance}, "", nil
}

func (f *fakeServer) GetInstanceState(string) (*incus_api.InstanceState, string, error) {
	n := f.processes[min(f.calls, len(f.processes)-1)]
	f.calls++
	return &incus_api.InstanceState{Processes: n, StatusCode: f.status, Status: f.status.String()}, "", nil
}

func newTestExecutor(f *fakeServer) *IncusExecutor {
	e := NewIncusExecutorWithEmitter("", "", nil, true, false, false, base.NewLxdCEmitter())
	e.Client = f
	return e
}

func TestLaunchInstanceType(t *testing.T) {
	for _, x := range []struct {
		option, image, want, err string
		vm                       bool
	}{
		{"", "container", "container", "request received", false},
		{"container", "", "container", "request received", false},
		{"vm", "virtual-machine", "virtual-machine", "request received", true},
		{"vm", "virtual-machine", "", "doesn't support", false},
		{"vm", "container", "", "is for the type container", true},
		{"", "virtual-machine", "", "is for the type virtual-machine", true},
	} {
		f := &fakeServer{vm: x.vm, imageType: x.image}
		e := newTestExecutor(f)
		if err := e.SetInstanceType(x.option); err != nil {
			t.Fatal(err)
		}
		err := e.LaunchContainer("test", "image", nil)
		if err == nil || !strings.Contains(err.Error(), x.err) || string(f.req.Type) != x.want {
			t.Errorf("%+v: unexpected type %q or error %v", x, f.req.Type, err)
		}
	}
	if err := newTestExecutor(nil).SetInstanceType("jail"); err == nil {
		t.Error("invalid type accepted")
	}
}

func TestWaitAgentOfVM(t *testing.T) {
	for _, x := range []struct {
		instance  string
		processes []int64
		status    incus_api.StatusCode
		calls     int
		err       string
	}{
		{"container", nil, incus_api.Running, 0, ""},
		{"virtual-machine", []int64{-1, 12}, incus_api.Running, 2, ""},
		{"virtual-machine", []int64{-1}, incus_api.Stopped, 1, "is Stopped"},
		{"virtual-machine", []int64{-1}, incus_api.Running, 0, "isn't available"},
	} {
		f := &fakeServer{instance: x.instance, processes: x.processes, status: x.status}
		err := newTestExecutor(f).WaitAgentOfVM("test", 1)
		if x.err == "" && err != nil || x.err != "" && (err == nil || !strings.Contains(err.Error(), x.err)) {
			t.Errorf("%+v: unexpected error %v", x, err)
		}
		if x.calls > 0 && f.calls != x.calls {
			t.Errorf("%+v: unexpected calls %d", x, f.calls)
		}
	}
}
