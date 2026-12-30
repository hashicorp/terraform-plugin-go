// Copyright IBM Corp. 2020, 2026
// SPDX-License-Identifier: MPL-2.0

package tf6server

import (
	"context"
	"testing"
)

func TestServerStoppableContext(t *testing.T) {
	t.Parallel()

	s, ok := New("registry.terraform.io/hashicorp/test", nil).(*server)
	if !ok {
		t.Fatalf("expected *server")
	}

	ctx1, cancel1 := s.stoppableContext(context.Background())
	defer cancel1()

	ctx2, cancel2 := s.stoppableContext(context.Background())
	cancel2()

	if ctx2.Err() == nil {
		t.Fatalf("expected ctx2 to be canceled after calling cancel2")
	}
	if ctx1.Err() != nil {
		t.Fatalf("expected ctx1 to still be active before stop, got: %s", ctx1.Err())
	}

	s.stop()

	<-ctx1.Done()

	ctx3, cancel3 := s.stoppableContext(context.Background())
	defer cancel3()

	if ctx3.Err() != nil {
		t.Fatalf("expected new context after stop to be active, got: %s", ctx3.Err())
	}
}
