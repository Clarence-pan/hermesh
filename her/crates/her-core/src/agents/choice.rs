//! What a bot's sub-agents run on when that is not what its conversation runs on: the owner's
//! choice, one for all of the bot's conversations. A sub-agent takes it as it starts and keeps it.

use her_llm::AuthStatus;
use her_llm::Model;
use her_llm::ModelRegistry;
use her_llm::ThinkingLevel;
use her_protocol::bot::SubAgentModel;
use parking_lot::Mutex;
use std::sync::Arc;
use std::sync::atomic::AtomicBool;
use std::sync::atomic::Ordering;

use crate::session::Session;

/// The choice as it is now, shared by the service and the bot's conversations. `None` follows the
/// conversation.
#[derive(Default)]
pub struct SubAgentChoice {
    chosen: Mutex<Option<SubAgentModel>>,
    /// The owner was told that it cannot be used. Once is enough until it changes or works again.
    warned: AtomicBool,
}

impl SubAgentChoice {
    pub fn new(chosen: Option<SubAgentModel>) -> Arc<Self> {
        Arc::new(Self { chosen: Mutex::new(chosen), warned: AtomicBool::new(false) })
    }

    pub fn set(&self, chosen: Option<SubAgentModel>) {
        *self.chosen.lock() = chosen;
        self.warned.store(false, Ordering::Release);
    }
}

/// The model, when its provider is there and has what it needs to answer. May read saved keys
/// (the keychain), so it blocks.
fn usable(llm: &ModelRegistry, reference: &str) -> Option<Arc<Model>> {
    let resolved = llm.resolve(reference).ok()?;
    let provider = llm.provider(&resolved.model.provider)?;
    (!matches!(provider.auth.status(&provider.id), AuthStatus::Missing(_))).then_some(resolved.model)
}

/// What a sub-agent that `root` starts now runs on; `None`: what `root` does. A choice that
/// cannot be used does not stop the work: it goes on with `root`'s model, and the owner hears.
pub(super) async fn model_for(root: &Session, llm: &Arc<ModelRegistry>) -> Option<(Arc<Model>, ThinkingLevel)> {
    let choice = root.state.lock().sub_agent_choice.clone()?;
    let chosen = choice.chosen.lock().clone()?;
    let (llm, reference) = (llm.clone(), chosen.model.clone());
    match tokio::task::spawn_blocking(move || usable(&llm, &reference)).await.ok().flatten() {
        Some(model) => {
            choice.warned.store(false, Ordering::Release);
            let thinking = model.resolve_thinking(chosen.thinking);
            Some((model, thinking))
        }
        None => {
            if !choice.warned.swap(true, Ordering::AcqRel) {
                root.warn(format!(
                    "the sub-agents' model '{}' is not available (its provider is disconnected or has no key); they use this conversation's model until it is back",
                    chosen.model
                ));
            }
            None
        }
    }
}
