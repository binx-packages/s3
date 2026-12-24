# s3

Amazon S3 for [BinX](https://binx-lang.org), and the servers that speak its language: MinIO, RustFS, Cloudflare R2, Ceph... Upload, download, list, copy and delete, presigned links, uploads in parts, files of any size.

```
import s3

fn main() -> ! {
  let bills = s3.client()?.bucket("cafe-factures")   // credentials and region as the AWS SDKs find them

  bills.put("2026/117.txt", "Latte: 14.37 $".to_bytes())?
  let bill = bills.get("2026/117.txt")?
  print("{bill.info.size} bytes, stored as {bill.info.content_type}")

  print(bills.presign_get("2026/117.txt", 900)?)     // a link that works for 15 minutes
}
```

Add it with `binx add github.com/binx-packages/s3`. A longer example, run by the tests: [examples/factures.bx](examples/factures.bx).

## Contents

- [Clients and settings](#clients-and-settings)
- [Uploading](#uploading)
- [Downloading](#downloading)
- [Files of any size](#files-of-any-size)
- [Head, delete, copy](#head-delete-copy)
- [Listing](#listing)
- [Presigned links](#presigned-links)
- [Uploads in parts](#uploads-in-parts)
- [Buckets](#buckets)
- [Failures](#failures)
- [Retries and time limits](#retries-and-time-limits)
- [What it doesn't do](#what-it-doesnt-do)
- [Speed](#speed)
- [Tests](#tests)

## Clients and settings

`s3.client()` finds the credentials, region and address as the AWS SDKs do (see [aws](https://github.com/binx-packages/aws)). For a server of your own:

```
let session = aws.session_with("us-east-1", aws.credentials(key, secret, ""))
let c = s3.client_with(session, s3.Settings(endpoint: "http://127.0.0.1:9000"))?
```

Or leave the code alone and set `AWS_ENDPOINT_URL_S3=http://127.0.0.1:9000`.

A client can be shared by every process: they share the connections kept open.

| Setting | Default | |
|---|---|---|
| `endpoint` | `""` | The server's address. `""`: `AWS_ENDPOINT_URL_S3`, `AWS_ENDPOINT_URL`, the profile, then AWS (FIPS and IPv6 addresses too). |
| `address` | `Auto` | `Auto`: the bucket in the host's name on AWS (`bucket.s3...`), in the path elsewhere. `PathStyle` and `HostStyle` force one. |
| `connect_ms` | 10,000 | To connect, TLS included. |
| `total_ms` | 0 (none) | For one whole download. |
| `max_size` | 64 MB | The most `get` holds in memory. |
| `part_size` | 8 MB | Files and streams go in parts of this size (5 MB to 5 GB). |
| `parallel` | 4 | Parts sent at the same time. |
| `parallel_downloads` | 1 | `get_file` downloads objects bigger than `part_size` in parts, this many at a time. For a server with a fast network, where S3's limit is on each connection. Where the line itself is the limit it's slower: at home, 100 MB took 1.7 s with 1, and 2 to 5 s with 4. |
| `sign_bodies` | `true` | Sign each body's SHA-256. `false` saves the work where TLS already protects the body. |
| `ca_file` | `""` | The certificate authorities to trust (PEM); `""` for the system's. |
| `max_list` | 1,000,000 | The most entries `list_all`, `uploads` and `parts` gather. |

The session has the rest: `session.with_timeout(ms)` (how long the server may stay silent, 30 s), `session.with_attempts(n)` (3), `session.in_region(name)`, `session.traced(start, end)` (OpenTelemetry's attributes, with `aws.s3.bucket` and `aws.s3.key`). `HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY` are honoured.

## Uploading

```
let s = bills.put_with("2026/117.pdf", data, s3.PutOptions(
  content_type: "application/pdf",
  metadata: {"ville": "Montréal"},
))?
print(s.etag)
```

`PutOptions`, all optional: `content_type`, `content_encoding`, `content_language`, `content_disposition`, `cache_control`, `metadata` (in any language), `storage_class`, and:

- `if_none_match: "*"`: only if the key is free. `if_match: etag`: only if nobody changed the object since. `Conflict` otherwise.
- `checksum: true`: S3 checks the SHA-256 on the way in and keeps it, and `get` checks it on the way out. Buckets with Object Lock need it.
- `headers`: any other header S3 knows, like `x-amz-tagging`, `x-amz-acl` or `x-amz-server-side-encryption`.

## Downloading

`get(key)` gives an `Object`: its `body` (Bytes) and its `info` (`size`, `etag`, `content_type`, `metadata`, `modified_ms`, `version_id`...). `get_with` takes `GetOptions`:

```
let start = bills.get_with("2026/117.pdf", s3.GetOptions(range: s3.bytes_from(0, 100)))?   // or s3.last_bytes(100)

let fresh = bills.get_with("menu.json", s3.GetOptions(if_none_match: etag)) catch e {
  if s3.not_modified(e) {
    print("the copy we have is still good")
  }
  return e
}
```

Also `version_id`, `if_match`, `if_modified_since` and `if_unmodified_since` (`s3.http_date(t)`), `answer_with` (headers S3 answers with instead of the object's own) and `headers`.

An object stored gzipped comes back as it was stored, never unpacked on the way.

## Files of any size

None of these holds the whole object in memory:

| | |
|---|---|
| `put_file(key, path, options)` | Uploads a file, in parts when it's bigger than `part_size`. |
| `put_from(key, next, options)` | Uploads what `next` gives, block after block, until `none`: data whose size isn't known yet. |
| `get_file(key, path, options)` | Downloads into a file, removed if the download fails. |
| `get_to(key, sink, options)` | Gives the bytes to `sink` as they arrive, up to 64 KB at a time. |

```
bills.put_file("journal/2026.csv", "journal.csv", s3.PutOptions(content_type: "text/csv"))?
bills.get_file("journal/2026.csv", "copy.csv", s3.GetOptions())?

bills.put_from("live.log", fn() -> Bytes?! { lines.receive() }, s3.PutOptions())?   // from a channel
```

- An upload holds a few parts at a time: 90 MB with the default settings, whatever the file's size. If it fails, the parts already sent are deleted.
- A download that breaks goes on from where it was, as long as the object hasn't changed.
- S3 takes 10,000 parts: `put_file` makes them bigger when it must, and `put_from` stops at 80 GB unless `part_size` is raised.
- **A gzip file can't be uploaded with `put_file`**: BinX reads those unpacked, so it's refused (`Invalid`) rather than stored wrong. `put` works, with the bytes.

This package has its own small HTTP client, because BinX's (`std/http`) holds every answer whole in memory.

## Head, delete, copy

```
let info = bills.head("2026/117.pdf")?          // everything but the bytes
if bills.exists("2026/118.pdf")? { ... }

bills.delete("2026/117.pdf")?                   // fine if it isn't there
bills.delete_version("2026/117.pdf", version)?
let left = bills.delete_many(keys)?             // 1,000 per request; gives those S3 couldn't delete, and why

bills.copy("2026/117.pdf", "archives/117.pdf")?
bills.copy_with("117.pdf", "117.pdf", s3.CopyOptions(from_bucket: "autre-seau", replace: s3.PutOptions(content_type: "application/pdf")))?
```

`CopyOptions`: `from_bucket`, `from_version`, `replace` (the copy's own type and metadata), `if_match`, `headers`.

## Listing

```
for e in bills.list_all("2026/")? {             // every page
  print("{e.key}: {e.size} bytes")
}

var token = ""
while true {                                    // page by page
  let page = bills.list(s3.ListOptions(prefix: "2026/", delimiter: "/", token: token))?
  print("{page.objects.len()} objects, folders: {page.folders.join(", ")}")
  token = page.next
  if token == "" {
    break
  }
}
```

Also `limit` (1,000 per page at most) and `start_after`.

## Presigned links

A link makes one request without credentials, for 1 second to 7 days:

```
let down = bills.presign_get("2026/117.pdf", 900)?
let named = bills.presign_get_with("2026/117.pdf", 900, s3.GetOptions(answer_with: {"content-disposition": "attachment; filename=\"facture.pdf\""}))?

let up = bills.presign_put("photo.jpg", 300)?                                               // PUT the bytes there
let strict = bills.presign_put_with("photo.jpg", 300, s3.PutOptions(content_type: "image/jpeg"))?
// strict.url, and strict.headers: the PUT must send exactly those
```

`presign(method, key, seconds, query, headers)` makes any other. Nothing is sent to make a link, so when browsers reach the server at another address than your program does, make links with a second client that has that `endpoint`.

## Uploads in parts

`put_file` and `put_from` do this for you. By hand, to send parts from several machines or go on after a restart:

```
let up = bills.start_upload("film.mp4", s3.PutOptions(content_type: "video/mp4"))?
let one = up.part(1, first)?                    // 5 MB to 5 GB each, but for the last; in any order, from any process
let two = up.part(2, second)?
up.complete([one, two])?                        // or up.abort()
```

| | |
|---|---|
| `up.parts()` | The parts S3 has. |
| `up.copy_part(n, key, bucket, range)` | A part made from an object S3 has: how to copy more than 5 GB. |
| `up.presign_part(n, seconds)` | A link to upload one part. |
| `bucket.upload(key, id, options)` | An upload started before (`up.id`). |
| `bucket.uploads(prefix)` | Those started and never finished: their parts are paid for until aborted. |

## Buckets

`c.create_bucket(name)`, `c.delete_bucket(name)` (empty ones), `c.bucket_exists(name)`, `c.buckets()`.

For what has no function here (versioning, lifecycle rules, tags, policies), `c.ask` signs and sends any S3 request, with retries and failures:

```
c.ask(s3.Ask(op: "PutBucketVersioning", method: "PUT", bucket: "cafe-factures", query: "versioning=", body: xml.to_bytes()))?
```

## Failures

| Kind | When |
|---|---|
| `NotFound` | No such object, bucket or upload |
| `Conflict` | A condition doesn't hold (`PreconditionFailed`, `NotModified`), the bucket exists or isn't empty |
| `Forbidden` | Not allowed |
| `Unauthorized` | Wrong or expired credentials |
| `Invalid` | A wrong name, setting or request, another region's bucket, too big for memory |
| `Unavailable` | No answer, a time limit, throttling or a server error, after the retries |
| `Failed` | An answer that isn't S3's, or bytes that don't match their checksum |

```
let bill = bills.get("2026/118.pdf") catch NotFound {
  return NotFound("no such bill")
}
```

The fields have S3's own `code`, the `status`, the `request_id`, and the bucket's `region` when it's another one. HEAD answers have no body, so their code is guessed from the status.

## Retries and time limits

Throttling, server errors and lost answers are tried again (3 attempts in all, with growing pauses), but only when doing it twice is doing it once. An upload with a condition, creating a bucket and completing an upload aren't repeated when they may have been done: the failure then has `maybe_done` in its fields, and `head` tells.

A signature refused because this computer's clock is off is made again with the server's time.

The time limit is on silence, so a big transfer can take as long as it needs while bytes keep coming; `total_ms` limits a whole download.

## What it doesn't do

- **Checksums other than SHA-256** (CRC32, CRC32C, CRC64NVME): they're neither sent nor checked. A download to a file or a function isn't checked against its SHA-256 either, only `get`'s is.
- **S3 Express One Zone, access point ARNs, Transfer Acceleration, multi-region buckets (SigV4a), S3 Select, HTML form uploads (POST), requests without credentials.**
- **Following a bucket to its region**: the failure names it.
- **Keys with `.` or `..` between slashes** are refused: servers and proxies take them for folders.

## Speed

`bench/run.sh`, against a stand-in server that answers from memory, so it measures the client. Apple M1, the middle of three rounds taken in turns; Go is the AWS SDK for Go v2, Rust the AWS SDK for Rust (`aws-sdk-s3`), BinX with its default settings.

| | Go | Rust | BinX |
|---|---|---|---|
| Upload 1 KB, one at a time | 10,000/s | 11,600/s | **16,500/s** |
| Download 1 KB, one at a time | 10,200/s | 11,300/s | **16,100/s** |
| Download 1 KB, 16 at a time | 23,900/s | 45,500/s | **61,100/s** |
| List 1,000 objects | 179/s | 1,010/s | 1,050/s |
| Download 256 MB to a file | 1,500 MB/s | 1,500 MB/s | 1,440 MB/s |
| Upload a 256 MB file in parts | 1,470 MB/s | 2,580 MB/s | 2,720 MB/s |
| Memory, small objects | 19 to 22 MB | 16 to 21 MB | 8 MB |
| Memory, uploading 256 MB | 19 MB | 48 MB | 86 MB |

Differences of a few percent are noise, and a big download waits mostly for the disk: from one run to the next it went from 1,000 to 1,900 MB/s, in all three.

Against a real server, the server is most of the wait. With MinIO on the same computer, one run each: 1 KB downloads 2,410/s (Go), 2,440/s (Rust) and 2,860/s (BinX); lists of 1,000 objects 56/s, 74/s and 56/s; 256 MB uploads 260 to 300 MB/s in all three.

A list in the form S3 sends is read in one pass over its bytes; one in any other form goes through the [xml](https://github.com/binx-packages/xml) package, which is slower and gives the same result. An upload in parts holds `parallel` parts of `part_size` bytes in memory: smaller ones use less.

## Tests

```
./test.sh          # MinIO; S3_SERVER=rustfs for RustFS, --all for both
```

Needs Docker. Every operation runs against a real server; pretend ones are slow, silent, cut, wrong, hostile or throttling; downloads and uploads run over 200 simulated networks that break; and 100% of the lines run. Signing is checked against AWS's published examples in the aws package. The main operations were also run against S3 itself (December 2026): objects, ranges, conditions, copies, lists, uploads in parts and signed links.

MinIO stopped publishing images: the tests use Chainguard's build of its last source.

## License

[Apache-2.0](LICENSE).
