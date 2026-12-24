// The work of bench/client.bx, with the AWS SDK for Go v2.
package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/feature/s3/manager"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	ctx := context.Background()
	c := s3.New(s3.Options{
		Region:       "ca-central-1",
		Credentials:  credentials.NewStaticCredentialsProvider("AKIA", "none", ""),
		BaseEndpoint: aws.String("http://127.0.0.1:23990"),
		UsePathStyle: true,
		// As the BinX package: a body's checksum only when asked for.
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
	})
	b := aws.String("b")
	small := bytes.Repeat([]byte("x"), 1024)

	get := func(key string) {
		o, err := c.GetObject(ctx, &s3.GetObjectInput{Bucket: b, Key: &key})
		check(err)
		_, err = io.ReadAll(o.Body)
		check(err)
		o.Body.Close()
	}

	switch os.Args[1] {
	case "put":
		t := time.Now()
		for i := 0; i < 20000; i++ {
			_, err := c.PutObject(ctx, &s3.PutObjectInput{Bucket: b, Key: aws.String("size-1024"), Body: bytes.NewReader(small)})
			check(err)
		}
		fmt.Printf("%.0f a second\n", 20000/time.Since(t).Seconds())
	case "get":
		t := time.Now()
		for i := 0; i < 20000; i++ {
			get("size-1024")
		}
		fmt.Printf("%.0f a second\n", 20000/time.Since(t).Seconds())
	case "get16":
		t := time.Now()
		var wg sync.WaitGroup
		for w := 0; w < 16; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := 0; i < 5000; i++ {
					get("size-1024")
				}
			}()
		}
		wg.Wait()
		fmt.Printf("%.0f a second\n", 80000/time.Since(t).Seconds())
	case "list":
		t := time.Now()
		for i := 0; i < 300; i++ {
			p, err := c.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: b, EncodingType: "url"})
			check(err)
			if len(p.Contents) != 1000 {
				panic("short list")
			}
		}
		fmt.Printf("%.0f a second\n", 300/time.Since(t).Seconds())
	case "download":
		t := time.Now()
		for i := 0; i < 5; i++ {
			o, err := c.GetObject(ctx, &s3.GetObjectInput{Bucket: b, Key: aws.String("size-268435456")})
			check(err)
			f, err := os.Create(os.Args[2])
			check(err)
			_, err = io.Copy(f, o.Body)
			check(err)
			o.Body.Close()
			check(f.Close())
		}
		fmt.Printf("%.0f MB a second\n", 5*256/time.Since(t).Seconds())
	case "upload":
		up := manager.NewUploader(c, func(u *manager.Uploader) { u.PartSize = 8 << 20; u.Concurrency = 4 })
		t := time.Now()
		for i := 0; i < 5; i++ {
			f, err := os.Open(os.Args[2])
			check(err)
			_, err = up.Upload(ctx, &s3.PutObjectInput{Bucket: b, Key: aws.String("big"), Body: f})
			check(err)
			f.Close()
		}
		fmt.Printf("%.0f MB a second\n", 5*256/time.Since(t).Seconds())
	}
}
