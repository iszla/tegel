package connect_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"connectrpc.com/connect"
	"connectrpc.com/grpchealth"
	"connectrpc.com/grpcreflect"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/iszla/tegel/core/health"
	tconnect "github.com/iszla/tegel/modules/connect"
	"github.com/iszla/tegel/tegeltest"
)

const echoPath = "/tegel.test.v1.EchoService/Echo"

// echoService builds a handler the way generated code does, without codegen.
func echoService(opts ...connect.HandlerOption) (string, http.Handler) {
	mux := http.NewServeMux()
	mux.Handle(echoPath, connect.NewUnaryHandler(echoPath, func(ctx context.Context, req *connect.Request[wrapperspb.StringValue]) (*connect.Response[wrapperspb.StringValue], error) {
		switch req.Msg.GetValue() {
		case "panic":
			panic("boom")
		case "missing":
			return nil, connect.NewError(connect.CodeNotFound, errors.New("no such thing"))
		}
		return connect.NewResponse(wrapperspb.String(req.Msg.GetValue() + " from " + tconnect.Peer(ctx))), nil
	}, opts...))
	return "/tegel.test.v1.EchoService/", mux
}

func echoClient(srv *tegeltest.Server, opts ...connect.ClientOption) *connect.Client[wrapperspb.StringValue, wrapperspb.StringValue] {
	return connect.NewClient[wrapperspb.StringValue, wrapperspb.StringValue](http.DefaultClient, srv.URL+echoPath, opts...)
}

func TestServesConnectAndGRPC(t *testing.T) {
	app := tegeltest.New(t)
	c := tconnect.New(app)
	c.Handle(echoService(c.Options()...))
	srv := tegeltest.Start(t, app)

	for name, opts := range map[string][]connect.ClientOption{"connect": nil, "grpc-web": {connect.WithGRPCWeb()}} {
		res, err := echoClient(srv, opts...).CallUnary(context.Background(), connect.NewRequest(wrapperspb.String("hi")))
		if err != nil || res.Msg.GetValue() == "" {
			t.Fatalf("%s: %v", name, err)
		}
	}
	_, err := echoClient(srv).CallUnary(context.Background(), connect.NewRequest(wrapperspb.String("missing")))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("err %v", err)
	}
}

func TestPanicsBecomeInternalErrors(t *testing.T) {
	app := tegeltest.New(t)
	c := tconnect.New(app)
	c.Handle(echoService(c.Options()...))
	srv := tegeltest.Start(t, app)
	_, err := echoClient(srv).CallUnary(context.Background(), connect.NewRequest(wrapperspb.String("panic")))
	if connect.CodeOf(err) != connect.CodeInternal {
		t.Fatalf("err %v", err)
	}
	// the server survives
	if _, err := echoClient(srv).CallUnary(context.Background(), connect.NewRequest(wrapperspb.String("ok"))); err != nil {
		t.Fatal(err)
	}
}

func TestHealthFollowsAppReadiness(t *testing.T) {
	app := tegeltest.New(t)
	c := tconnect.New(app)
	c.Handle(echoService(c.Options()...))
	var down bool
	app.Health().Add(health.Check{Name: "dep", Func: func(context.Context) error {
		if down {
			return errors.New("down")
		}
		return nil
	}})
	srv := tegeltest.Start(t, app)
	client := grpchealth.NewClient(http.DefaultClient, srv.URL)
	check := func(service string) (grpchealth.Status, error) {
		res, err := client.Check(context.Background(), &grpchealth.CheckRequest{Service: service})
		if err != nil {
			return 0, err
		}
		return res.Status, nil
	}
	for _, svc := range []string{"", "tegel.test.v1.EchoService"} {
		if st, err := check(svc); err != nil || st != grpchealth.StatusServing {
			t.Fatalf("%q: %v %v", svc, st, err)
		}
	}
	down = true
	if st, _ := check(""); st != grpchealth.StatusNotServing {
		t.Fatalf("status %v", st)
	}
	if _, err := check("other.Service"); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("unknown service: %v", err)
	}
}

func TestReflectionListsServices(t *testing.T) {
	app := tegeltest.New(t)
	c := tconnect.New(app)
	c.Handle(echoService(c.Options()...))
	srv := tegeltest.Start(t, app)
	var protocols http.Protocols
	protocols.SetUnencryptedHTTP2(true)
	h2c := &http.Client{Transport: &http.Transport{Protocols: &protocols}}
	stream := grpcreflect.NewClient(h2c, srv.URL, connect.WithGRPC()).NewStream(context.Background())
	defer func() { _, _ = stream.Close() }()
	names, err := stream.ListServices()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"tegel.test.v1.EchoService", "grpc.health.v1.Health"} {
		if !slices.ContainsFunc(names, func(n protoreflect.FullName) bool { return string(n) == want }) {
			t.Errorf("missing %s in %v", want, names)
		}
	}
}

func TestReflectionAndHealthCanBeDisabled(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_CONNECT_REFLECTION=false", "TEGEL_CONNECT_HEALTH=false"))
	c := tconnect.New(app)
	c.Handle(echoService(c.Options()...))
	srv := tegeltest.Start(t, app)
	_, err := grpchealth.NewClient(http.DefaultClient, srv.URL).Check(context.Background(), &grpchealth.CheckRequest{})
	if connect.CodeOf(err) != connect.CodeNotFound && connect.CodeOf(err) != connect.CodeUnimplemented {
		t.Fatalf("health still served: %v", err)
	}
}

func TestDuplicateServiceIsAnError(t *testing.T) {
	app := tegeltest.New(t)
	c := tconnect.New(app)
	c.Handle(echoService())
	c.Handle(echoService())
	if err := app.Start(context.Background()); err == nil {
		t.Fatal("expected error")
	}
}
