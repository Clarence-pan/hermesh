//! 构建标识。锁文件和 `her --version` 仍只报语义化版本；握手里再带上提交号。

/// 这次构建对应的 git 短提交。不在检出里编译时为空。
pub fn git_commit() -> &'static str {
    option_env!("HER_GIT_COMMIT").unwrap_or("")
}

/// `version+commit`。commit 为空，或 version 里已经有 `+`，保持原样，避免拼两次。
pub fn join_build(version: &str, commit: &str) -> String {
    let commit = commit.trim();
    if commit.is_empty() || version.contains('+') {
        return version.to_string();
    }
    if version.is_empty() {
        return commit.to_string();
    }
    format!("{version}+{commit}")
}

/// initialize 的 `server_info.version`。旧的 hermeshd 只转发这一段，所以提交号写在这里。
pub fn reported_version() -> String {
    join_build(env!("CARGO_PKG_VERSION"), git_commit())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn join_keeps_a_plain_version_and_does_not_append_twice() {
        assert_eq!(join_build("0.2.0", ""), "0.2.0");
        assert_eq!(join_build("9.9", "   "), "9.9");
        assert_eq!(join_build("0.2.0", "abc123def456"), "0.2.0+abc123def456");
        assert_eq!(
            join_build("0.2.0+abc123def456", "abc123def456"),
            "0.2.0+abc123def456"
        );
        assert_eq!(join_build("", "abc123def456"), "abc123def456");
    }

    #[test]
    fn the_embedded_commit_is_hex_or_absent_and_the_handshake_carries_it_once() {
        let commit = git_commit();
        assert!(
            commit.is_empty() || commit.bytes().all(|b| b.is_ascii_hexdigit()),
            "{commit}"
        );
        let reported = reported_version();
        if commit.is_empty() {
            assert_eq!(reported, env!("CARGO_PKG_VERSION"));
        } else {
            assert_eq!(reported, format!("{}+{commit}", env!("CARGO_PKG_VERSION")));
        }
    }
}
