package rpc

import (
	"context"

	"github.com/SelfHold/parley/core/model"
	"github.com/SelfHold/parley/core/rpc/pb"
)

func (s *Service) LinkAccounts(ctx context.Context, r *pb.LinkRequest) (*pb.LinkAccountsReply, error) {
	h, err := s.hub()
	if err != nil {
		return nil, err
	}
	return &pb.LinkAccountsReply{AccountIds: h.LinkAccounts(r.Url)}, nil
}

func (s *Service) OpenLink(ctx context.Context, r *pb.LinkRequest) (*pb.LinkTarget, error) {
	h, err := s.hub()
	if err != nil {
		return nil, err
	}
	t, err := h.OpenLink(ctx, r.AccountId, r.Url)
	if err != nil {
		return nil, toStatus(err)
	}
	return linkTargetToPB(&t), nil
}

func (s *Service) JoinLink(ctx context.Context, r *pb.LinkRequest) (*pb.LinkTarget, error) {
	h, err := s.hub()
	if err != nil {
		return nil, err
	}
	t, err := h.JoinLink(ctx, r.AccountId, r.Url)
	if err != nil {
		return nil, toStatus(err)
	}
	return linkTargetToPB(&t), nil
}

func linkTargetToPB(t *model.LinkTarget) *pb.LinkTarget {
	out := &pb.LinkTarget{
		Title: t.Title, About: t.About, AvatarUrl: t.Avatar, Kind: pb.ChatKind(t.Kind),
		Members: int32(t.Members), Request: t.Request, MessageId: t.MessageID,
	}
	if t.Chat != nil {
		out.Chat = chatToPB(t.Chat)
	}
	return out
}
