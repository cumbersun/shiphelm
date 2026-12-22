package larkabee

import (
	"context"
	"encoding/json"
	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	"testing"
)

type recallMessageGetterFake struct{}

func (recallMessageGetterFake) Get(context.Context, *larkim.GetMessageReq, ...larkcore.RequestOptionFunc) (*larkim.GetMessageResp, error) {
	var response larkim.GetMessageResp
	err := json.Unmarshal([]byte(`{"code":0,"data":{"items":[{"message_id":"om_one","chat_id":"oc_one","deleted":true,"msg_type":"text","create_time":"1792497000000","sender":{"id":"ou_one","id_type":"open_id","sender_type":"user"}}]}}`), &response)
	return &response, err
}
func TestSDKLarkMessageLookupPreservesRecallFact(t *testing.T) {
	lookup := &sdkLarkMessageLookup{messages: recallMessageGetterFake{}}
	msg, err := lookup.GetMessage(context.Background(), "om_one")
	if err != nil || !msg.Deleted || msg.ChatID != "oc_one" || msg.SenderID != "ou_one" {
		t.Fatalf("recall fact lost: %+v %v", msg, err)
	}
}
