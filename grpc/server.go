package xtremegrpc

import (
	"context"
	"log"
	"net"

	xtremetrace "github.com/globalxtreme/go-core/v2/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

type GRPCServer struct {
	listener net.Listener
	Server   *grpc.Server
}

type GRPCServerRegister interface {
	Register(*grpc.Server)
}

func (srv *GRPCServer) NewServer(address string) *GRPCServer {
	lis, err := net.Listen("tcp", address)
	if err != nil {
		log.Panicf("Failed to listen: %v", err)
	}
	// Interceptor ini hanya memindahkan header traceparent dari metadata ke context.
	// Di service yang belum memakai trace ID, metadata-nya memang tidak ada dan
	// context dikembalikan apa adanya.
	s := grpc.NewServer(grpc.UnaryInterceptor(traceUnaryInterceptor))

	srv.listener = lis
	srv.Server = s

	return srv
}

func (srv *GRPCServer) Register(interfaces ...GRPCServerRegister) *GRPCServer {
	for _, itf := range interfaces {
		itf.Register(srv.Server)
	}

	return srv
}

func (srv *GRPCServer) Serve() error {
	return srv.Server.Serve(srv.listener)
}

func traceUnaryInterceptor(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if values := md.Get(xtremetrace.Header); len(values) > 0 {
			ctx = xtremetrace.WithTraceparent(ctx, values[0])
		}
	}

	return handler(ctx, req)
}
