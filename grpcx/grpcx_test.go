package grpcx

import (
	"context"
	"errors"
	"net"
	"testing"

	"google.golang.org/grpc/metadata"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/dwi-mahardika05/go-paw-kit/apperr"
	"github.com/dwi-mahardika05/go-paw-kit/auth"
)

func TestError(t *testing.T) {
	for err, want := range map[error]codes.Code{
		apperr.NotFound("x"): codes.NotFound,
		errors.New("secret"): codes.Internal,
		context.Canceled:     codes.Canceled,
	} {
		got := Error(err)
		if status.Code(got) != want || status.Convert(got).Message() == "secret" {
			t.Error(err, got)
		}
	}
}

func TestServerAuthAndHealth(t *testing.T) {
	s := New(Options{Auth: func(_ context.Context, token string) (auth.Principal, error) {
		if token != "good" {
			return auth.Principal{}, apperr.Unauthorized("bad token")
		}
		return auth.Principal{Subject: "u"}, nil
	}})
	// A service that panics, so both auth and recovery are exercised.
	s.GRPC().RegisterService(&grpc.ServiceDesc{ServiceName: "t.T", HandlerType: (*any)(nil), Methods: []grpc.MethodDesc{{
		MethodName: "P",
		Handler: func(_ any, ctx context.Context, _ func(any) error, i grpc.UnaryServerInterceptor) (any, error) {
			return i(ctx, nil, &grpc.UnaryServerInfo{FullMethod: "/t.T/P"}, func(context.Context, any) (any, error) { panic("boom") })
		},
	}}}, struct{}{})
	ln := bufconn.Listen(1 << 20)
	done := make(chan error, 1)
	go func() { done <- s.Serve(ln) }()
	conn, err := grpc.NewClient("passthrough:///bufnet", grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return ln.DialContext(ctx) }))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	res, err := healthpb.NewHealthClient(conn).Check(context.Background(), &healthpb.HealthCheckRequest{})
	if err != nil || res.Status != healthpb.HealthCheckResponse_SERVING {
		t.Fatal(res, err)
	}
	for token, want := range map[string]codes.Code{"": codes.Unauthenticated, "bad": codes.Unauthenticated, "good": codes.Internal} {
		ctx := context.Background()
		if token != "" {
			ctx = metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
		}
		err := conn.Invoke(ctx, "/t.T/P", &healthpb.HealthCheckRequest{}, &healthpb.HealthCheckResponse{})
		if status.Code(err) != want {
			t.Error(token, err)
		}
	}
	if err := s.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
