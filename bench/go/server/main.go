// A stand-in S3 server that answers from memory, so a benchmark measures
// the client and not a disk: every object is as long as its key says
// ("size-1024"), every list has 1,000 entries.
package main

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
)

func main() {
	page := &bytes.Buffer{}
	page.WriteString(`<?xml version="1.0" encoding="UTF-8"?><ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Name>b</Name><EncodingType>url</EncodingType><KeyCount>1000</KeyCount><MaxKeys>1000</MaxKeys><IsTruncated>false</IsTruncated>`)
	for i := 0; i < 1000; i++ {
		fmt.Fprintf(page, `<Contents><Key>2026/factures/montreal-%06d.pdf</Key><LastModified>2026-12-23T15:04:05.000Z</LastModified><ETag>&#34;d41d8cd98f00b204e9800998ecf8427e&#34;</ETag><Size>%d</Size><StorageClass>STANDARD</StorageClass></Contents>`, i, 1000+i)
	}
	page.WriteString(`</ListBucketResult>`)
	data := bytes.Repeat([]byte("Montreal, Quebec"), 256<<20/16)

	log.Fatal(http.ListenAndServe("127.0.0.1:23990", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		q := r.URL.Query()
		w.Header().Set("ETag", `"d41d8cd98f00b204e9800998ecf8427e"`)
		switch {
		case r.Method == "GET" && q.Has("list-type"):
			w.Header().Set("Content-Type", "application/xml")
			w.Header().Set("Content-Length", strconv.Itoa(page.Len()))
			w.Write(page.Bytes())
		case r.Method == "GET":
			n, _ := strconv.Atoi(r.URL.Path[strings.LastIndex(r.URL.Path, "-")+1:])
			w.Header().Set("Content-Length", strconv.Itoa(n))
			w.Write(data[:n])
		case r.Method == "POST" && q.Has("uploads"):
			io.WriteString(w, `<InitiateMultipartUploadResult><Bucket>b</Bucket><Key>k</Key><UploadId>u1</UploadId></InitiateMultipartUploadResult>`)
		case r.Method == "POST":
			io.WriteString(w, `<CompleteMultipartUploadResult><ETag>"e-1"</ETag></CompleteMultipartUploadResult>`)
		}
	})))
}
