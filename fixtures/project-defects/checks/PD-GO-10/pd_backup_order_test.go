package ec2

// Check file: restores instances from a backup ConfigMap through a fake cluster client whose node
// listing is held for a while, and reports how many instances were in memory at the moment the
// client announced the restore as finished.

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/samber/lo"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clock "k8s.io/utils/clock/testing"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/karpenter/kwok/apis/v1alpha1"
)

func TestRestoreIsAnnouncedOnlyWithInstancesLoaded(t *testing.T) {
	const namespace = "kwok-check"
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}

	var saved []ec2types.Instance
	var objects []client.Object
	for i := 0; i < 3; i++ {
		id := fmt.Sprintf("i-%017d", i+1)
		saved = append(saved, ec2types.Instance{InstanceId: lo.ToPtr(id), LaunchTime: lo.ToPtr(time.Unix(int64(1000+i), 0))})
		objects = append(objects, &corev1.Node{
			ObjectMeta: metav1.ObjectMeta{Name: "node-" + id, Labels: map[string]string{v1alpha1.KwokLabelKey: v1alpha1.KwokLabelValue}},
			Spec:       corev1.NodeSpec{ProviderID: "aws:///zone-a/" + id},
		})
	}
	raw, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	objects = append(objects, &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "kwok-aws-instances-0", Namespace: namespace},
		Data:       map[string]string{"instances": string(raw)},
	})

	hold := make(chan struct{})
	kube := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).WithInterceptorFuncs(interceptor.Funcs{
		List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			if _, ok := list.(*corev1.NodeList); ok {
				<-hold
			}
			return c.List(ctx, list, opts...)
		},
	}).Build()

	c := &Client{
		rateLimiterProvider: NewNopRateLimiterProvider(),
		kubeClient:          kube,
		clock:               clock.NewFakeClock(time.Now()),
		namespace:           namespace,
		readBackupCompleted: make(chan struct{}),
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.ReadBackup(context.Background())
	}()

	loaded := -1
	select {
	case <-c.readBackupCompleted:
		loaded = countInstances(c)
		close(hold)
	case <-time.After(2 * time.Second):
		close(hold)
		<-c.readBackupCompleted
		loaded = countInstances(c)
	}
	<-done
	t.Logf("instances in memory when the restore was announced: %d of %d", loaded, len(saved))
	if loaded != len(saved) {
		t.Fatalf("ANNOUNCED BEFORE LOADED: %d of %d instances were in memory when waiting threads were released", loaded, len(saved))
	}
}

func countInstances(c *Client) int {
	n := 0
	c.instances.Range(func(_, _ any) bool {
		n++
		return true
	})
	return n
}
