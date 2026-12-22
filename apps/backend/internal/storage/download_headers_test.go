package storage

import (
	"context"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Use the real AWS serializer and HTTP transport, including the image-bed wrapper.
func TestPutObjectDownloadDispositionHTTPContract(t *testing.T) {
	for _, imagebed := range []bool{false, true} {
		t.Run(map[bool]string{false: "object-storage", true: "image-bed"}[imagebed], func(t *testing.T) {
			var header string
			var body []byte
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				header = r.Header.Get("Content-Disposition")
				body, _ = io.ReadAll(r.Body)
				w.WriteHeader(200)
			}))
			defer server.Close()
			client := &S3Client{bucket: "test", client: s3.NewFromConfig(aws.Config{Region: "test", Credentials: credentials.NewStaticCredentialsProvider("test", "test", "")}, func(o *s3.Options) { o.BaseEndpoint = aws.String(server.URL); o.UsePathStyle = true })}
			in := PutObjectInput{Key: "report.csv", ContentType: "text/csv", ContentDisposition: `attachment; filename="report.csv"`, Body: []byte("a,b\n1,2\n")}
			var err error
			if imagebed {
				bed := &ImageBedClient{backend: client, max: 1024, allow: []string{"text/csv"}}
				_, err = bed.PutObject(context.Background(), in)
			} else {
				_, err = client.Put(context.Background(), in)
			}
			if err != nil {
				t.Fatal(err)
			}
			if header != in.ContentDisposition || string(body) != string(in.Body) {
				t.Fatalf("header=%q body=%q", header, body)
			}
		})
	}
}
