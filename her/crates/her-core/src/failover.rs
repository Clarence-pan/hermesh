//! Failover across Her's primary model and the ordered fallbacks.
//!
//! The chain is `[primary, fallbacks…]`. A call that ends in an error counts, and a timeout
//! counts the same way. Context overflow does not: that is the window, not the provider.
//! After `threshold` consecutive failures (default 3) the model is skipped until
//! `cooldown` (default one hour) elapses. The next call uses the first model in order whose
//! cooldown has ended. When every model is still cooling, the one whose cooldown ends soonest
//! is used anyway, so a turn is never stuck with nowhere to call.
//!
//! A successful call clears that model's consecutive count. It does not clear anyone else's
//! cooldown: the failed model stays skipped until the hour is up, then the next call tries it
//! again because it is earlier in the chain. Health is remembered in the session log, so a
//! restart during the hour still skips the model.
//!
//! An old config that only names one model migrates to that primary and an empty fallback list.

use her_llm::ErrorKind;
use her_llm::ThinkingLevel;
use her_protocol::FailoverKind;
use her_protocol::ModelFallbacks;
use serde::Deserialize;
use serde::Serialize;

/// One model's place in the chain.
#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) struct ChainSlot {
    pub model: String,
    pub thinking: ThinkingLevel,
}

/// The primary plus its fallbacks, primary first.
pub(crate) fn chain(primary_model: &str, primary_thinking: ThinkingLevel, fallbacks: Option<&ModelFallbacks>) -> Vec<ChainSlot> {
    let mut out = vec![ChainSlot { model: primary_model.to_string(), thinking: primary_thinking }];
    if let Some(policy) = fallbacks {
        for slot in &policy.models {
            out.push(ChainSlot { model: slot.model.clone(), thinking: slot.thinking });
        }
    }
    out
}

/// A provider failure counts. Context overflow is the conversation's size, not the model being down.
pub(crate) fn counts_as_model_failure(kind: ErrorKind) -> bool {
    kind != ErrorKind::ContextOverflow
}

pub(crate) fn failure_is_timeout(kind: ErrorKind) -> bool {
    kind == ErrorKind::Timeout
}

#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct SlotHealth {
    #[serde(default)]
    pub consecutive_failures: u32,
    /// Unix milliseconds. Zero means the model is not cooling.
    #[serde(default)]
    pub cooldown_until_ms: u64,
}

/// Health of the chain, written into the session log when it changes.
#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
pub struct FailoverSnapshot {
    #[serde(default)]
    pub active: usize,
    #[serde(default)]
    pub slots: Vec<SlotHealth>,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) struct FailoverState {
    pub active: usize,
    pub slots: Vec<SlotHealth>,
}

/// The active model changed.
#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) struct Switch {
    pub from: usize,
    pub to: usize,
    pub failures: u32,
    pub cooldown_until_ms: u64,
    pub timeout: bool,
    pub kind: FailoverKind,
}

impl FailoverState {
    pub(crate) fn new(len: usize) -> Self {
        Self { active: 0, slots: vec![SlotHealth::default(); len.max(1)] }
    }

    /// A new primary or a new fallback list starts the counts over.
    pub(crate) fn reset(&mut self, len: usize) {
        *self = Self::new(len);
    }

    pub(crate) fn snapshot(&self) -> FailoverSnapshot {
        FailoverSnapshot { active: self.active, slots: self.slots.clone() }
    }

    pub(crate) fn restore(&mut self, snap: FailoverSnapshot, len: usize) {
        let len = len.max(1);
        let mut slots = snap.slots;
        slots.truncate(len);
        slots.resize(len, SlotHealth::default());
        self.slots = slots;
        self.active = snap.active.min(len - 1);
    }

    pub(crate) fn choice<'a>(&self, slots: &'a [ChainSlot]) -> Option<&'a ChainSlot> {
        slots.get(self.active)
    }

    /// The model for the next call. Moves back to an earlier model whose cooldown has ended.
    pub(crate) fn select(&mut self, now_ms: u64) -> Option<Switch> {
        let next = self.pick(now_ms);
        self.move_to(next, now_ms, None)
    }

    pub(crate) fn observe_success(&mut self) -> bool {
        let Some(slot) = self.slots.get_mut(self.active) else { return false };
        if slot.consecutive_failures == 0 {
            return false;
        }
        slot.consecutive_failures = 0;
        true
    }

    /// Count one failed call. `timeout` is only the call that crosses the threshold.
    pub(crate) fn observe_failure(&mut self, timeout: bool, now_ms: u64, threshold: u32, cooldown_ms: u64) -> Option<Switch> {
        let threshold = threshold.max(1);
        let slot = self.slots.get_mut(self.active)?;
        slot.consecutive_failures = slot.consecutive_failures.saturating_add(1);
        if slot.consecutive_failures < threshold {
            return None;
        }
        let failures = slot.consecutive_failures;
        slot.consecutive_failures = 0;
        slot.cooldown_until_ms = now_ms.saturating_add(cooldown_ms.max(1));
        // Only step to a model that is free right now. If everyone is cooling, stay: the
        // next `select` uses the one that recovers first, instead of bouncing on this call.
        let next = (0..self.slots.len()).find(|i| self.available(*i, now_ms))?;
        self.move_to(next, now_ms, Some((failures, timeout)))
    }

    fn available(&self, index: usize, now_ms: u64) -> bool {
        self.slots.get(index).is_some_and(|s| s.cooldown_until_ms <= now_ms)
    }

    /// First model in order that is not cooling. If all are, the one that cools down first.
    fn pick(&self, now_ms: u64) -> usize {
        if let Some(i) = (0..self.slots.len()).find(|i| self.available(*i, now_ms)) {
            return i;
        }
        self.slots
            .iter()
            .enumerate()
            .min_by_key(|(_, s)| s.cooldown_until_ms)
            .map(|(i, _)| i)
            .unwrap_or(0)
    }

    fn move_to(&mut self, next: usize, now_ms: u64, tripped: Option<(u32, bool)>) -> Option<Switch> {
        if next == self.active {
            return None;
        }
        let from = self.active;
        let recovered = tripped.is_none() && next < from && self.available(next, now_ms);
        let cooldown_until_ms = self.slots.get(from).map(|s| s.cooldown_until_ms).unwrap_or(0);
        self.active = next;
        let (failures, timeout) = tripped.unwrap_or((0, false));
        Some(Switch {
            from,
            to: next,
            failures,
            cooldown_until_ms: if recovered { 0 } else { cooldown_until_ms },
            timeout,
            kind: if recovered { FailoverKind::Recover } else { FailoverKind::Failover },
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use her_protocol::FallbackModel;
    use her_protocol::DEFAULT_FAILOVER_COOLDOWN_SECS;
    use her_protocol::DEFAULT_FAILOVER_THRESHOLD;
    use serde::Deserialize;
    use serde_json::json;
    use serde_json::Value;

    /// What a single-model config becomes. Bot files migrate through serde defaults; this is the
    /// spec those defaults have to match.
    struct MigratedModel {
        model: String,
        thinking: ThinkingLevel,
        fallbacks: ModelFallbacks,
    }

    #[derive(Deserialize)]
    struct RawConfig {
        #[serde(default)]
        model: Option<String>,
        #[serde(default)]
        thinking: Option<ThinkingLevel>,
        #[serde(default)]
        primary: Option<FallbackModel>,
        #[serde(default)]
        fallbacks: Option<ModelFallbacks>,
    }

    /// A blob with only `model` and `thinking` is the old shape: primary, no fallbacks, default
    /// threshold and cooldown. Missing threshold or cooldown on a newer blob use those defaults too.
    fn migrate_model_config(value: &Value) -> Result<MigratedModel, String> {
        let raw: RawConfig = serde_json::from_value(value.clone()).map_err(|e| e.to_string())?;
        let (model, thinking) = match (&raw.model, &raw.primary) {
            (Some(model), _) if !model.trim().is_empty() => (model.trim().to_string(), raw.thinking.unwrap_or_default()),
            (_, Some(primary)) if !primary.model.trim().is_empty() => (primary.model.trim().to_string(), primary.thinking),
            _ => return Err("model config has no model".into()),
        };
        let fallbacks = raw.fallbacks.unwrap_or_default().normalized();
        Ok(MigratedModel { model, thinking, fallbacks })
    }

    fn policy(threshold: u32, cooldown_secs: u64, models: &[(&str, ThinkingLevel)]) -> ModelFallbacks {
        ModelFallbacks {
            models: models.iter().map(|(m, t)| FallbackModel { model: (*m).into(), thinking: *t }).collect(),
            threshold,
            cooldown_secs,
        }
    }

    fn state(n: usize) -> FailoverState {
        FailoverState::new(n)
    }

    #[test]
    fn old_single_model_migrates_to_primary_with_empty_fallbacks() {
        let got = migrate_model_config(&json!({"model": "openai/gpt", "thinking": "high"})).unwrap();
        assert_eq!(got.model, "openai/gpt");
        assert_eq!(got.thinking, ThinkingLevel::High);
        assert!(got.fallbacks.models.is_empty());
        assert_eq!(got.fallbacks.threshold, DEFAULT_FAILOVER_THRESHOLD);
        assert_eq!(got.fallbacks.cooldown_secs, DEFAULT_FAILOVER_COOLDOWN_SECS);
    }

    #[test]
    fn missing_threshold_and_cooldown_use_defaults() {
        let got = migrate_model_config(&json!({
            "model": "a/b",
            "thinking": "low",
            "fallbacks": { "models": [{ "model": "c/d", "thinking": "high" }] }
        }))
        .unwrap();
        assert_eq!(got.fallbacks.models.len(), 1);
        assert_eq!(got.fallbacks.models[0].model, "c/d");
        assert_eq!(got.fallbacks.models[0].thinking, ThinkingLevel::High);
        assert_eq!(got.fallbacks.threshold, 3);
        assert_eq!(got.fallbacks.cooldown_secs, 3600);
    }

    #[test]
    fn configured_policy_is_kept() {
        let got = migrate_model_config(&json!({
            "model": "a/b",
            "thinking": "off",
            "fallbacks": {
                "models": [{ "model": "c/d", "thinking": "max" }],
                "threshold": 2,
                "cooldown_secs": 120
            }
        }))
        .unwrap();
        assert_eq!(got.thinking, ThinkingLevel::Off);
        assert_eq!(got.fallbacks, policy(2, 120, &[("c/d", ThinkingLevel::Max)]));
    }

    #[test]
    fn primary_object_without_a_flat_model_still_migrates() {
        let got = migrate_model_config(&json!({
            "primary": { "model": "p/m", "thinking": "medium" }
        }))
        .unwrap();
        assert_eq!(got.model, "p/m");
        assert_eq!(got.thinking, ThinkingLevel::Medium);
        assert!(got.fallbacks.models.is_empty());
    }

    #[test]
    fn chain_is_primary_then_fallback_order() {
        let fb = policy(3, 3600, &[("b/two", ThinkingLevel::Low), ("c/three", ThinkingLevel::High)]);
        let slots = chain("a/one", ThinkingLevel::Off, Some(&fb));
        assert_eq!(slots[0].model, "a/one");
        assert_eq!(slots[1].model, "b/two");
        assert_eq!(slots[2].model, "c/three");
        assert_eq!(slots[2].thinking, ThinkingLevel::High);
    }

    #[test]
    fn threshold_switches_on_the_third_failure_and_not_before() {
        let mut s = state(3);
        assert!(s.observe_failure(false, 0, 3, 3_600_000).is_none());
        assert!(s.observe_failure(false, 0, 3, 3_600_000).is_none());
        assert_eq!(s.active, 0);
        let sw = s.observe_failure(false, 1_000, 3, 3_600_000).unwrap();
        assert_eq!(sw.from, 0);
        assert_eq!(sw.to, 1);
        assert_eq!(sw.failures, 3);
        assert_eq!(sw.kind, FailoverKind::Failover);
        assert_eq!(sw.cooldown_until_ms, 1_000 + 3_600_000);
        assert!(!sw.timeout);
        assert_eq!(s.active, 1);
    }

    #[test]
    fn timeouts_count_toward_the_threshold() {
        let mut s = state(2);
        assert!(s.observe_failure(true, 0, 3, 1000).is_none());
        assert!(s.observe_failure(false, 0, 3, 1000).is_none());
        let sw = s.observe_failure(true, 50, 3, 1000).unwrap();
        assert!(sw.timeout, "the call that crosses the threshold was a timeout");
        assert_eq!(sw.to, 1);
        assert_eq!(s.slots[0].consecutive_failures, 0);
    }

    #[test]
    fn a_timeout_and_another_failure_share_one_counter() {
        let mut s = state(2);
        s.observe_failure(true, 0, 2, 1000);
        let sw = s.observe_failure(false, 0, 2, 1000).unwrap();
        assert!(!sw.timeout);
        assert_eq!(sw.failures, 2);
    }

    #[test]
    fn success_resets_the_streak_but_not_another_models_cooldown() {
        let mut s = state(2);
        s.observe_failure(false, 0, 3, 10_000);
        s.observe_failure(false, 0, 3, 10_000);
        assert!(s.observe_success());
        assert_eq!(s.slots[0].consecutive_failures, 0);
        assert!(s.observe_failure(false, 0, 3, 10_000).is_none());
        assert!(s.observe_failure(false, 0, 3, 10_000).is_none());
        assert_eq!(s.active, 0, "the streak started over after the success");

        let sw = s.observe_failure(false, 0, 3, 10_000).unwrap();
        assert_eq!(sw.to, 1);
        s.observe_success();
        assert_eq!(s.slots[0].cooldown_until_ms, 10_000);
        assert!(s.select(5_000).is_none());
        assert_eq!(s.active, 1);
    }

    #[test]
    fn cooldown_expiry_retries_the_earlier_model() {
        let mut s = state(3);
        s.observe_failure(false, 0, 1, 1_000);
        assert_eq!(s.active, 1);
        assert!(s.select(999).is_none());
        let back = s.select(1_000).unwrap();
        assert_eq!(back.kind, FailoverKind::Recover);
        assert_eq!(back.to, 0);
        assert_eq!(back.failures, 0);
        assert_eq!(s.active, 0);
    }

    #[test]
    fn failover_follows_list_order() {
        let mut s = state(3);
        assert_eq!(s.observe_failure(false, 0, 1, 5_000).unwrap().to, 1);
        assert_eq!(s.observe_failure(false, 0, 1, 5_000).unwrap().to, 2);
        assert!(s.observe_failure(false, 0, 1, 5_000).is_none(), "the last model stays when nothing else is free");
        assert_eq!(s.active, 2);
        // Everyone is still cooling, so the next call is forced onto the soonest model.
        let forced = s.select(4_999).unwrap();
        assert_eq!(forced.to, 0);
        assert_eq!(forced.kind, FailoverKind::Failover);
        assert!(s.select(5_000).is_none(), "that model is active again once its cooldown ends");
    }

    #[test]
    fn when_every_model_is_cooling_the_soonest_is_used() {
        let mut s = state(2);
        s.slots[0].cooldown_until_ms = 5_000;
        s.slots[1].cooldown_until_ms = 8_000;
        s.active = 1;
        let sw = s.select(0).unwrap();
        assert_eq!(sw.to, 0);
        assert_eq!(sw.kind, FailoverKind::Failover, "it is still cooling, so this is not a recovery");
        assert_eq!(s.active, 0);
    }

    #[test]
    fn context_overflow_is_not_a_model_failure_and_a_timeout_is() {
        assert!(!counts_as_model_failure(ErrorKind::ContextOverflow));
        assert!(counts_as_model_failure(ErrorKind::Timeout));
        assert!(counts_as_model_failure(ErrorKind::Network));
        assert!(counts_as_model_failure(ErrorKind::Auth));
        assert!(failure_is_timeout(ErrorKind::Timeout));
        assert!(!failure_is_timeout(ErrorKind::Network));
    }

    #[test]
    fn normalize_clamps_and_drops_blank_models() {
        let got = ModelFallbacks {
            models: vec![
                FallbackModel { model: "  ".into(), thinking: ThinkingLevel::Off },
                FallbackModel { model: " p/m ".into(), thinking: ThinkingLevel::Low },
            ],
            threshold: 0,
            cooldown_secs: 1,
        }
        .normalized();
        assert_eq!(got.threshold, 1);
        assert_eq!(got.cooldown_secs, 60);
        assert_eq!(got.models.len(), 1);
        assert_eq!(got.models[0].model, "p/m");
    }
}
