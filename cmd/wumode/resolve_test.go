package main

import (
	"testing"

	"github.com/google/uuid"
)

func TestPickRouteKeepsPinnedDevice(t *testing.T) {
	project, first, second := uuid.New(), uuid.New(), uuid.New()
	rows := []projectAccess{
		{Project: project, Device: first, Manager: first, Unified: true},
		{Project: project, Device: second, Manager: second, Unified: true},
	}
	got, err := pickRoute(rows, project, second)
	if err != nil || got.Device != second {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestImplicitRouteRejectsConflictingHubs(t *testing.T) {
	project := uuid.New()
	_, err := pickRoute([]projectAccess{{Project: project, Origin: "https://first.example"}, {Project: project, Origin: "https://second.example"}}, project, uuid.Nil)
	if err != errAmbiguous {
		t.Fatal("conflicting Hubs silently resolved")
	}
}

func TestPinnedDeviceCannotUseManagementAlias(t *testing.T) {
	project, device := uuid.New(), uuid.New()
	_, err := pickRoute([]projectAccess{{Project: project, Device: uuid.New(), Manager: device, Unified: true}}, project, device)
	if err != errDenied {
		t.Fatal("management alias used as execution identity")
	}
}

func TestApplyCheckoutLeavesExplicitFlags(t *testing.T) {
	args := []string{"--project", uuid.NewString(), "status"}
	got, _, err := applyCheckout(args, t.TempDir(), uuid.NewString())
	if err != nil || len(got) != 3 || got[0] != "--project" {
		t.Fatalf("%v %v", got, err)
	}
	got, _, err = applyCheckout([]string{"doctor"}, t.TempDir(), "")
	if err != nil || len(got) != 1 || got[0] != "doctor" {
		t.Fatalf("%v %v", got, err)
	}
}

func TestUnifiedDefaultNeverCrossesWorkspaceOrPin(t *testing.T) {
	a := projectAccess{Device: uuid.New(), Workspace: uuid.New(), Project: uuid.New(), Origin: "https://one", Unified: true}
	b := a
	b.Device = uuid.New()
	b.Explicit = true
	for _, rows := range [][]projectAccess{{a, b}, {b, a}} {
		got, err := pickRoute(rows, a.Project, uuid.Nil)
		if err != nil || got.Device != a.Device {
			t.Fatal(got, err)
		}
		got, err = pickRoute(rows, a.Project, b.Device)
		if err != nil || got.Device != b.Device {
			t.Fatal(got, err)
		}
	}
	b.Workspace = uuid.New()
	if _, err := pickRoute([]projectAccess{a, b}, a.Project, uuid.Nil); err != errAmbiguous {
		t.Fatal(err)
	}
}
