package cmd

import (
	"fmt"
	"time"

	"github.com/bizshuk/gosdk/v2/db"
	"github.com/spf13/viper"

	"github.com/bizshuk/rag/model"
	"github.com/bizshuk/rag/svc/retrieve"
	"github.com/bizshuk/rag/svc/store"
	"github.com/bizshuk/rag/svc/upstream"
)

func openStore() (*store.Store, error) {
	if err := db.Init(); err != nil {
		return nil, fmt.Errorf("連線資料庫 (DB_DSN 寫進 %s/.env): %w", model.CONFIG_DIR, err)
	}
	return store.New(db.Default.DB()), nil
}

func openIndex() (*upstream.Index, error) {
	return upstream.NewIndex(viper.GetString("qdrant_host"), viper.GetInt("qdrant_port"), viper.GetString("qdrant_collection"))
}

func openEmbedder() *upstream.Embedder {
	return upstream.NewEmbedder(viper.GetString("embed_base_url"), viper.GetString("embed_model"),
		viper.GetInt("embed_dim"), time.Duration(viper.GetInt("embed_timeout_seconds"))*time.Second)
}

// openRetriever 組出檢索服務; 呼叫端負責 close.
func openRetriever() (svc *retrieve.Service, close func() error, err error) {
	st, err := openStore()
	if err != nil {
		return nil, nil, err
	}
	ix, err := openIndex()
	if err != nil {
		return nil, nil, err
	}
	return retrieve.New(st, ix, openEmbedder(), viper.GetInt("search_candidates")), ix.Close, nil
}

func loadKB(id string) (model.KB, error) {
	kb := model.KB{ID: id}
	if !viper.IsSet("kbs." + id) {
		return kb, fmt.Errorf("設定沒有知識庫 kbs.%s", id)
	}
	if err := viper.UnmarshalKey("kbs."+id, &kb); err != nil {
		return kb, fmt.Errorf("設定 kbs.%s: %w", id, err)
	}
	return kb, nil
}
