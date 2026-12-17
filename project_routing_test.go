package api_client_go

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/felix-186/api-client-go/api"
	"github.com/felix-186/api-client-go/apicontext"
	"github.com/felix-186/api-client-go/config"
	"github.com/felix-186/api-client-go/core"
	"github.com/felix-186/api-client-go/flow"
	"github.com/felix-186/api-client-go/local_grpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

type projectAuthServer struct {
	core.UnimplementedAppServiceServer
}

func (projectAuthServer) GetToken(ctx context.Context, _ *api.TokenRequest) (*api.Response, error) {
	ids := metadata.ValueFromIncomingContext(ctx, config.XRequestProject)
	if len(ids) != 1 || ids[0] == "" {
		return nil, fmt.Errorf("invalid authentication project %v", ids)
	}
	body := fmt.Sprintf(`{"accessToken":"token-%s","expiresAt":4102444800}`, ids[0])
	return &api.Response{Status: true, Code: 200, Result: []byte(body)}, nil
}

type projectEngineServer struct {
	flow.UnimplementedEngineServiceServer
}

func (projectEngineServer) Run(ctx context.Context, req *flow.RunRequest) (*flow.RunResponse, error) {
	ids := metadata.ValueFromIncomingContext(ctx, config.XRequestProject)
	tokens := metadata.ValueFromIncomingContext(ctx, config.XRequestHeaderAuthorization)
	if len(ids) != 1 || ids[0] != req.ProjectId || len(tokens) != 1 {
		return nil, fmt.Errorf("inconsistent request: projects=%v body=%q token count=%d", ids, req.ProjectId, len(tokens))
	}
	return &flow.RunResponse{Job: ids[0] + "/" + tokens[0]}, nil
}

func TestProjectCredentials(t *testing.T) {
	for _, tc := range []struct {
		kind          config.KeyType
		project, want string
	}{
		{config.Tenant, "pinned", "token-base"},
		{config.Project, "pinned", "token-pinned"},
		{config.Project, "", "token-request"},
	} {
		s := local_grpc.NewServer()
		core.RegisterAppServiceServer(s, projectAuthServer{})
		cli, cleanup, err := NewLocalClient(config.Config{Type: tc.kind, ProjectId: tc.project}, s)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(cleanup)
		got, err := cli.AuthClient.TokenForProject("request")
		if err != nil || got != tc.want {
			t.Fatalf("wrong project for %s credentials (configured project %q): %v", tc.kind, tc.project, err)
		}
	}
}

func TestProjectRouting(t *testing.T) {
	config.SetDefaultProjectID("fallback")
	t.Cleanup(config.ResetDefaultProjectID)
	for _, mode := range []string{"local", "network"} {
		t.Run(mode, func(t *testing.T) {
			cfg := config.Config{Type: config.Project, LiteMode: true}
			var cli *Client
			var cleanup func()
			var err error
			if mode == "local" {
				s := local_grpc.NewServer()
				core.RegisterAppServiceServer(s, projectAuthServer{})
				flow.RegisterEngineServiceServer(s, projectEngineServer{})
				cli, cleanup, err = NewLocalClient(cfg, s)
			} else {
				lis, listenErr := net.Listen("tcp", "127.0.0.1:0")
				if listenErr != nil {
					t.Fatal(listenErr)
				}
				s := grpc.NewServer()
				core.RegisterAppServiceServer(s, projectAuthServer{})
				flow.RegisterEngineServiceServer(s, projectEngineServer{})
				go s.Serve(lis)
				defer s.Stop()
				cfg.GatewayGrpc = lis.Addr().String()
				cli, cleanup, err = NewClient(nil, cfg)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer cleanup()
			ctx := apicontext.SetProjectID(t.Context(), "context")
			for _, tc := range []struct {
				ctx      context.Context
				id, want string
			}{
				{t.Context(), "", "fallback/token-fallback"},
				{ctx, "", "context/token-context"},
				{ctx, "explicit", "explicit/token-explicit"},
				{apicontext.SetToken(ctx, "custom"), "", "context/custom"},
				{apicontext.SetToken(ctx, "custom"), "explicit", "explicit/custom"},
				{t.Context(), "", "fallback/token-fallback"},
			} {
				res, err := cli.Run(tc.ctx, tc.id, "", nil, nil)
				if err != nil {
					t.Fatal(err)
				}
				if res.Job != tc.want {
					t.Fatalf("got %q, want %q", res.Job, tc.want)
				}
			}
		})
	}
}

func TestProjectHTTPRouting(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id := r.Header.Get(config.XRequestProject); id != "context" {
			t.Errorf("HTTP project = %q", id)
		}
		wantToken := "Bearer token-context"
		switch r.URL.Path {
		case "/core/fileServer/mediaLibrary/context/file.txt":
			wantToken = "token-context"
		case "/core/t/schema":
		default:
			t.Errorf("unexpected HTTP path %q", r.URL.Path)
		}
		if token := r.Header.Get(config.XRequestHeaderAuthorization); token != wantToken {
			t.Error("HTTP token does not match request project")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := grpc.NewServer()
	core.RegisterAppServiceServer(s, projectAuthServer{})
	go s.Serve(lis)
	defer s.Stop()
	cli, cleanup, err := NewClient(nil, config.Config{
		Type: config.Project, LiteMode: true, GatewayGrpc: lis.Addr().String(),
		Gateway: strings.TrimPrefix(server.URL, "http://"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	ctx := apicontext.SetProjectID(t.Context(), "context")
	var result map[string]any
	if err := cli.RestQueryTableSchema(ctx, "", nil, &result); err != nil {
		t.Fatal(err)
	}
	if _, err := cli.DownloadFileData(ctx, "", "file.txt"); err != nil {
		t.Fatal(err)
	}
}
