//! 编译时记下 git 提交。版本号在多次构建之间可以不变，界面要靠这段区分正在跑的是哪一次构建。
fn main() {
    println!("cargo:rustc-env=HER_GIT_COMMIT={}", git_commit());
    println!("cargo:rerun-if-changed=build.rs");
}

fn git_commit() -> String {
    let manifest = std::env::var("CARGO_MANIFEST_DIR").unwrap_or_default();
    let Ok(output) = std::process::Command::new("git")
        .args(["-C", &manifest, "rev-parse", "--short=12", "HEAD"])
        .output()
    else {
        return String::new();
    };
    if !output.status.success() {
        return String::new();
    }
    let hash = String::from_utf8_lossy(&output.stdout).trim().to_string();
    if (7..=40).contains(&hash.len()) && hash.bytes().all(|b| b.is_ascii_hexdigit()) {
        hash
    } else {
        String::new()
    }
}
