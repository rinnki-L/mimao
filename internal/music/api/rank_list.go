package api

import (
	"context"

	"github.com/rinnki-L/mimao/internal/music/client"
	"github.com/rinnki-L/mimao/internal/music/models"
)

// FetchRankList is GET /ocean/v6/rank/list (plat=2 + withsong=1 + parentid=0).
func FetchRankList(ctx context.Context, s *Session) ([]models.Rank, error) {
	id, err := s.EnsureDevice(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := s.Client.SendEndpoint(ctx, id, client.Endpoint{
		Origin: client.OriginGateway,
		Path:   "/ocean/v6/rank/list",
		Method: "GET",
		Params: map[string]string{"plat": "2", "withsong": "1", "parentid": "0"},
	}, false, false)
	if err != nil {
		return nil, err
	}
	return convertRankList(resp.Bytes)
}

func convertRankList(data []byte) ([]models.Rank, error) {
	env, err := DecodeEnvelopeErrcode(data)
	if err != nil {
		return nil, err
	}
	if err := EnsureBusinessSuccess(env.Status, env.ErrorCode, "排行榜目录"); err != nil {
		return nil, err
	}
	root, err := RequiredWireMap(env.Data, "data")
	if err != nil {
		return nil, err
	}
	items, err := WireList(root["info"], "info")
	if err != nil {
		return nil, err
	}
	ranks := make([]models.Rank, 0, len(items))
	for _, raw := range items {
		wire, err := RequiredWireMap(raw, "榜单项")
		if err != nil {
			return nil, client.NewAPIError(client.KindDecode, "榜单项不是 object")
		}
		ranks = append(ranks, models.Rank{
			ID:          WireText(wire["rankid"]),
			Title:       WireText(wire["rankname"]),
			Subtitle:    WireText(wire["rankdesc"]),
			CoverURL:    cover240(WireText(wire["rankpic"])),
			Tags:        WireText(wire["tags"]),
			TopSongName: WireText(wire["songname"]),
			RankType:    OptionalInt(wire["rank_type"]),
		})
	}
	return ranks, nil
}
