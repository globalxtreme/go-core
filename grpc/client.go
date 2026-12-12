package xtremegrpc

import (
	"context"
	"log"
	"time"

	xtremepkg "github.com/globalxtreme/go-core/v2/pkg"
	xtremetrace "github.com/globalxtreme/go-core/v2/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

type GRPCClient struct {
	Ctx    context.Context
	Conn   *grpc.ClientConn
	Cancel context.CancelFunc
}

func (client *GRPCClient) RPCDialClient(host string, timeout ...time.Duration) context.CancelFunc {
	dialTimeout := xtremepkg.RPCDialTimeout
	if len(timeout) > 0 {
		dialTimeout = timeout[0]
	}

	ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)

	conn, err := grpc.DialContext(ctx, host, grpc.WithInsecure(), grpc.WithBlock())
	if err != nil {
		log.Panicf("Did not connect to %s: %v", host, err)
	}

	client.Ctx = ctx
	client.Conn = conn
	client.Cancel = cancel

	cleanup := func() {
		client.Cancel()
		client.Conn.Close()
	}

	return cleanup
}

// OutgoingContext menyalin trace ID dari context request ke metadata gRPC, supaya
// service tujuan melanjutkan trace yang sama. Pakai hasilnya sebagai context pemanggilan
// RPC:
//
//	res, err := client.SomeRPC(xtremegrpc.OutgoingContext(r.Context()), req)
//
// Tanpa trace yang berjalan, context dikembalikan apa adanya.
func OutgoingContext(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}

	tp := xtremetrace.Traceparent(ctx)
	if tp == "" {
		return ctx
	}

	return metadata.AppendToOutgoingContext(ctx, xtremetrace.Header, tp)
}
