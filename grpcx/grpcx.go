// Package grpcx builds a gRPC server with recovery, request logging, health checking and
// optional authentication, and plugs it into lifecycle.
package grpcx

import (
	"context"
	"crypto/rand"
	"errors"
	"net"
	"net/http"
	"runtime/debug"
	"slices"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/dwi-mahardika05/go-paw-kit/apperr"
	"github.com/dwi-mahardika05/go-paw-kit/auth"
	"github.com/dwi-mahardika05/go-paw-kit/lifecycle"
	"github.com/dwi-mahardika05/go-paw-kit/logger"
)

type Options struct {
	Addr          string             // e.g. ":9090"
	Auth          auth.Authenticator // nil: no authentication
	Public        []string           // full method names that skip Auth; health checks always do
	ServerOptions []grpc.ServerOption
}

type Server struct {
	addr   string
	grpc   *grpc.Server
	health *health.Server
}

func New(o Options) *Server {
	public := append([]string{healthpb.Health_Check_FullMethodName, healthpb.Health_Watch_FullMethodName,
		healthpb.Health_List_FullMethodName}, o.Public...)

	// prepare adds the request logger and, when configured, the caller.
	prepare := func(ctx context.Context, method string) (context.Context, error) {
		ctx = logger.With(ctx, "request_id", rand.Text(), "method", method)
		if o.Auth == nil || slices.Contains(public, method) {
			return ctx, nil
		}
		md, _ := metadata.FromIncomingContext(ctx)
		var header string
		if v := md.Get("authorization"); len(v) > 0 {
			header = v[0]
		}
		token, ok := auth.Bearer(header)
		if !ok {
			return ctx, status.Error(codes.Unauthenticated, "authentication required")
		}
		p, err := o.Auth(ctx, token)
		if err != nil {
			return ctx, err
		}
		return auth.NewContext(ctx, p), nil
	}
	// finish converts panics and errors to statuses and logs the call.
	finish := func(ctx context.Context, start time.Time, errp *error) {
		log := logger.FromContext(ctx)
		if v := recover(); v != nil {
			log.Error("panic", "value", v, "stack", string(debug.Stack()))
			*errp = status.Error(codes.Internal, "internal server error")
		}
		cause := *errp
		*errp = Error(cause)
		args := []any{"code", status.Code(*errp).String(), "duration_ms", time.Since(start).Milliseconds()}
		if status.Code(*errp) == codes.Internal || status.Code(*errp) == codes.Unknown {
			args = append(args, "error", cause.Error())
		}
		log.Info("rpc", args...)
	}

	unary := func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (resp any, err error) {
		start := time.Now()
		ctx, perr := prepare(ctx, info.FullMethod)
		defer finish(ctx, start, &err)
		if perr != nil {
			return nil, perr
		}
		return next(ctx, req)
	}
	stream := func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, next grpc.StreamHandler) (err error) {
		start := time.Now()
		ctx, perr := prepare(ss.Context(), info.FullMethod)
		defer finish(ctx, start, &err)
		if perr != nil {
			return perr
		}
		return next(srv, &wrapped{ss, ctx})
	}

	opts := append([]grpc.ServerOption{grpc.ChainUnaryInterceptor(unary), grpc.ChainStreamInterceptor(stream)},
		o.ServerOptions...)
	s := &Server{addr: o.Addr, grpc: grpc.NewServer(opts...), health: health.NewServer()}
	healthpb.RegisterHealthServer(s.grpc, s.health)
	return s
}

type wrapped struct {
	grpc.ServerStream
	ctx context.Context
}

func (w *wrapped) Context() context.Context { return w.ctx }

var httpCodes = map[int]codes.Code{
	http.StatusBadRequest:            codes.InvalidArgument,
	http.StatusUnprocessableEntity:   codes.InvalidArgument,
	http.StatusUnauthorized:          codes.Unauthenticated,
	http.StatusForbidden:             codes.PermissionDenied,
	http.StatusNotFound:              codes.NotFound,
	http.StatusConflict:              codes.AlreadyExists,
	http.StatusRequestEntityTooLarge: codes.ResourceExhausted,
	http.StatusTooManyRequests:       codes.ResourceExhausted,
}

// Error turns an error into a gRPC status. apperr errors keep their safe message; unknown
// errors become a generic Internal.
func Error(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := status.FromError(err); ok {
		return err
	}
	switch {
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, "canceled")
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "deadline exceeded")
	}
	e := apperr.From(err)
	code, ok := httpCodes[e.Status]
	if !ok {
		return status.Error(codes.Internal, "internal server error")
	}
	return status.Error(code, e.Message)
}

// GRPC is used to register your services.
func (s *Server) GRPC() *grpc.Server { return s.grpc }

// SetServing sets the overall health status.
func (s *Server) SetServing(ok bool) {
	v := healthpb.HealthCheckResponse_NOT_SERVING
	if ok {
		v = healthpb.HealthCheckResponse_SERVING
	}
	s.health.SetServingStatus("", v)
}

// Serve blocks until Shutdown.
func (s *Server) Serve(ln net.Listener) error {
	s.SetServing(true)
	if err := s.grpc.Serve(ln); !errors.Is(err, grpc.ErrServerStopped) {
		return err
	}
	return nil
}

// Shutdown waits for running calls, and cuts them off when ctx ends.
func (s *Server) Shutdown(ctx context.Context) error {
	s.health.Shutdown()
	done := make(chan struct{})
	go func() { s.grpc.GracefulStop(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		s.grpc.Stop()
		return ctx.Err()
	}
}

// Register listens on Options.Addr and hands the server to the lifecycle manager.
func (s *Server) Register(m *lifecycle.Manager) error {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return err
	}
	m.BeforeStop(func() { s.SetServing(false) })
	m.Server("grpc", func() error { return s.Serve(ln) }, s.Shutdown)
	return nil
}
