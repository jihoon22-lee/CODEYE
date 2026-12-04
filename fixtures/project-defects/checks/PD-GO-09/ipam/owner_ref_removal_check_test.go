package ipam

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Removing one owner reference must keep every other owner reference.
func TestOwnerRefRemovalKeepsTheOthers(t *testing.T) {
	refs := func() []metav1.OwnerReference {
		return []metav1.OwnerReference{
			{APIVersion: "ipam.metal3.io/v1alpha1", Kind: "IPPool", Name: "first"},
			{APIVersion: "ipam.metal3.io/v1alpha1", Kind: "IPPool", Name: "second"},
			{APIVersion: "ipam.metal3.io/v1alpha1", Kind: "IPPool", Name: "third"},
			{APIVersion: "ipam.metal3.io/v1alpha1", Kind: "IPPool", Name: "fourth"},
		}
	}
	objType := metav1.TypeMeta{APIVersion: "ipam.metal3.io/v1alpha1", Kind: "IPPool"}
	for _, gone := range []string{"first", "second", "third", "fourth"} {
		out, err := deleteOwnerRefFromList(refs(), objType, metav1.ObjectMeta{Name: gone})
		if err != nil {
			t.Fatalf("removing %s: %v", gone, err)
		}
		left := map[string]bool{}
		for _, r := range out {
			left[r.Name] = true
		}
		for _, name := range []string{"first", "second", "third", "fourth"} {
			if name == gone && left[name] {
				t.Errorf("removing %s: it is still listed", gone)
			}
			if name != gone && !left[name] {
				t.Errorf("removing %s: %s was dropped as well (left %v)", gone, name, out)
			}
		}
		if len(out) != 3 {
			t.Errorf("removing %s: %d references left, want 3", gone, len(out))
		}
	}
}
