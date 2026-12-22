/**
 * @file packages/local-conversation-contract/testkit/link.go
 * @module local-conversation-contract/testkit
 * @description 内存 Fake Platform WebSocket，可确定性注入断线、丢帧、重复帧和连接代次替换。
 * @owner Snow-Web3-BE
 */
package testkit

import (
	"context"
	"errors"
	"sync"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

var (
	ErrDisconnected    = errors.New("fake platform websocket disconnected")
	ErrFrameDropped    = errors.New("fake platform websocket frame dropped")
	ErrNoFrame         = errors.New("fake platform websocket has no frame")
	ErrStaleConnection = errors.New("fake platform websocket stale connection")
)

type queuedFrame struct {
	envelope protocol.Envelope
	dropped  bool
}

type ScriptedLink struct {
	mu              sync.Mutex
	connected       bool
	connectionID    string
	serverToGateway []queuedFrame
	gatewayToServer []queuedFrame
	dropNext        map[protocol.MessageType]bool
	duplicateNext   map[protocol.MessageType]bool
}

func NewScriptedLink() *ScriptedLink {
	return &ScriptedLink{connected: true, dropNext: map[protocol.MessageType]bool{}, duplicateNext: map[protocol.MessageType]bool{}}
}

func (l *ScriptedLink) DropNext(messageType protocol.MessageType) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.dropNext[messageType] = true
}

func (l *ScriptedLink) DuplicateNext(messageType protocol.MessageType) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.duplicateNext[messageType] = true
}

func (l *ScriptedLink) ReplaceConnection(connectionID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.connected = true
	l.connectionID = connectionID
}

func (l *ScriptedLink) Disconnect() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.connected = false
}

func (l *ScriptedLink) Reconnect(connectionID string) { l.ReplaceConnection(connectionID) }

func (l *ScriptedLink) ServerSend(_ context.Context, envelope protocol.Envelope) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.connected {
		return ErrDisconnected
	}
	l.serverToGateway = appendFault(l.serverToGateway, envelope, l.dropNext, l.duplicateNext)
	return nil
}

func (l *ScriptedLink) GatewaySend(_ context.Context, envelope protocol.Envelope) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.connected {
		return ErrDisconnected
	}
	if l.connectionID != "" && envelope.ConnectionID != l.connectionID {
		return ErrStaleConnection
	}
	l.gatewayToServer = appendFault(l.gatewayToServer, envelope, l.dropNext, l.duplicateNext)
	return nil
}

func (l *ScriptedLink) GatewayReceive(_ context.Context) (protocol.Envelope, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return pop(&l.serverToGateway)
}

func (l *ScriptedLink) ServerReceive(_ context.Context) (protocol.Envelope, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return pop(&l.gatewayToServer)
}

func appendFault(queue []queuedFrame, envelope protocol.Envelope, drops, duplicates map[protocol.MessageType]bool) []queuedFrame {
	if drops[envelope.Type] {
		delete(drops, envelope.Type)
		return append(queue, queuedFrame{dropped: true})
	}
	queue = append(queue, queuedFrame{envelope: envelope})
	if duplicates[envelope.Type] {
		delete(duplicates, envelope.Type)
		queue = append(queue, queuedFrame{envelope: envelope})
	}
	return queue
}

func pop(queue *[]queuedFrame) (protocol.Envelope, error) {
	if len(*queue) == 0 {
		return protocol.Envelope{}, ErrNoFrame
	}
	frame := (*queue)[0]
	*queue = (*queue)[1:]
	if frame.dropped {
		return protocol.Envelope{}, ErrFrameDropped
	}
	return frame.envelope, nil
}
