// The work of bench/client.bx, with the AWS SDK for Rust.
use aws_sdk_s3::config::{
    BehaviorVersion, Credentials, Region, RequestChecksumCalculation, ResponseChecksumValidation,
};
use aws_sdk_s3::primitives::ByteStream;
use aws_sdk_s3::types::{CompletedMultipartUpload, CompletedPart, EncodingType};
use aws_sdk_s3::Client;
use std::os::unix::fs::FileExt;
use std::sync::Arc;
use std::time::Instant;
use tokio::io::AsyncWriteExt;

const PART: u64 = 8 << 20;

async fn get(c: &Client) {
    let o = c.get_object().bucket("b").key("size-1024").send().await.unwrap();
    assert_eq!(o.body.collect().await.unwrap().into_bytes().len(), 1024);
}

// The SDK has no uploader of its own (Go's has): 8 MB parts, 4 at a time.
async fn upload(c: &Client, path: &str) {
    let f = Arc::new(std::fs::File::open(path).unwrap());
    let size = f.metadata().unwrap().len();
    let made = c.create_multipart_upload().bucket("b").key("big").send().await.unwrap();
    let id = made.upload_id().unwrap().to_string();
    let next = Arc::new(std::sync::atomic::AtomicU64::new(0));
    let mut workers = Vec::new();
    for _ in 0..4 {
        let (c, f, id, next) = (c.clone(), f.clone(), id.clone(), next.clone());
        workers.push(tokio::spawn(async move {
            let mut done = Vec::new();
            loop {
                let n = next.fetch_add(1, std::sync::atomic::Ordering::Relaxed);
                if n * PART >= size {
                    return done;
                }
                let f = f.clone();
                let data = tokio::task::spawn_blocking(move || {
                    let mut b = vec![0; PART.min(size - n * PART) as usize];
                    f.read_exact_at(&mut b, n * PART).unwrap();
                    b
                })
                .await
                .unwrap();
                let number = n as i32 + 1;
                let o = c
                    .upload_part()
                    .bucket("b")
                    .key("big")
                    .upload_id(&id)
                    .part_number(number)
                    .body(ByteStream::from(data))
                    .send()
                    .await
                    .unwrap();
                done.push(
                    CompletedPart::builder()
                        .part_number(number)
                        .set_e_tag(o.e_tag().map(String::from))
                        .build(),
                );
            }
        }));
    }
    let mut parts = Vec::new();
    for w in workers {
        parts.extend(w.await.unwrap());
    }
    parts.sort_by_key(|p| p.part_number());
    let all = CompletedMultipartUpload::builder().set_parts(Some(parts)).build();
    c.complete_multipart_upload()
        .bucket("b")
        .key("big")
        .upload_id(id)
        .multipart_upload(all)
        .send()
        .await
        .unwrap();
}

#[tokio::main]
async fn main() {
    let c = Client::from_conf(
        aws_sdk_s3::Config::builder()
            .behavior_version(BehaviorVersion::latest())
            .region(Region::new("ca-central-1"))
            .credentials_provider(Credentials::new("AKIA", "none", None, None, "bench"))
            .endpoint_url("http://127.0.0.1:23990")
            .force_path_style(true)
            // As the BinX package: a body's checksum only when asked for.
            .request_checksum_calculation(RequestChecksumCalculation::WhenRequired)
            .response_checksum_validation(ResponseChecksumValidation::WhenRequired)
            .build(),
    );
    let args: Vec<String> = std::env::args().collect();
    let t = Instant::now();
    match args[1].as_str() {
        "put" => {
            let small = vec![b'x'; 1024];
            for _ in 0..20000 {
                let body = ByteStream::from(small.clone());
                c.put_object().bucket("b").key("size-1024").body(body).send().await.unwrap();
            }
            println!("{:.0} a second", 20000.0 / t.elapsed().as_secs_f64());
        }
        "get" => {
            for _ in 0..20000 {
                get(&c).await;
            }
            println!("{:.0} a second", 20000.0 / t.elapsed().as_secs_f64());
        }
        "get16" => {
            let mut all = Vec::new();
            for _ in 0..16 {
                let c = c.clone();
                all.push(tokio::spawn(async move {
                    for _ in 0..5000 {
                        get(&c).await;
                    }
                }));
            }
            for w in all {
                w.await.unwrap();
            }
            println!("{:.0} a second", 80000.0 / t.elapsed().as_secs_f64());
        }
        "list" => {
            for _ in 0..300 {
                let o = c
                    .list_objects_v2()
                    .bucket("b")
                    .encoding_type(EncodingType::Url)
                    .send()
                    .await
                    .unwrap();
                assert_eq!(o.contents().len(), 1000);
            }
            println!("{:.0} a second", 300.0 / t.elapsed().as_secs_f64());
        }
        "download" => {
            for _ in 0..5 {
                let o = c.get_object().bucket("b").key("size-268435456").send().await.unwrap();
                let mut body = o.body;
                let mut f = tokio::fs::File::create(&args[2]).await.unwrap();
                while let Some(b) = body.try_next().await.unwrap() {
                    f.write_all(&b).await.unwrap();
                }
                f.flush().await.unwrap();
            }
            println!("{:.0} MB a second", 5.0 * 256.0 / t.elapsed().as_secs_f64());
        }
        "upload" => {
            for _ in 0..5 {
                upload(&c, &args[2]).await;
            }
            println!("{:.0} MB a second", 5.0 * 256.0 / t.elapsed().as_secs_f64());
        }
        _ => panic!("what?"),
    }
}
