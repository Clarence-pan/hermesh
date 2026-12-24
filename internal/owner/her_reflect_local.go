package owner

import (
	"context"

	"connectrpc.com/connect"

	localv1 "github.com/hermeshai/hermesh/gen/go/hermesh/local/v1"
)

func (l *localService) GetHerReflectionScope(ctx context.Context, _ *localv1.GetHerReflectionScopeRequest) (*localv1.GetHerReflectionScopeResponse, error) {
	return l.o().GetHerReflectionScope(ctx)
}

func (l *localService) StartHerReflection(ctx context.Context, req *localv1.StartHerReflectionRequest) (*localv1.StartHerReflectionResponse, error) {
	return l.o().StartHerReflection(ctx, req)
}

func (l *localService) WatchHerReflection(ctx context.Context, req *localv1.WatchHerReflectionRequest, stream *connect.ServerStream[localv1.HerReflectionEvent]) error {
	return l.o().WatchHerReflection(ctx, req.GetRunId(), stream.Send)
}

func (l *localService) SendHerReflection(ctx context.Context, req *localv1.SendHerReflectionRequest) (*localv1.SendHerReflectionResponse, error) {
	if err := l.o().SendHerReflection(req.GetRunId(), req.GetText()); err != nil {
		return nil, err
	}
	return &localv1.SendHerReflectionResponse{}, nil
}

func (l *localService) StopHerReflection(ctx context.Context, req *localv1.StopHerReflectionRequest) (*localv1.StopHerReflectionResponse, error) {
	if err := l.o().StopHerReflection(req.GetRunId()); err != nil {
		return nil, err
	}
	return &localv1.StopHerReflectionResponse{}, nil
}
