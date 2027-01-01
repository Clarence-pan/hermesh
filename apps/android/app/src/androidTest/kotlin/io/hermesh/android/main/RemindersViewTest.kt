package io.hermesh.android.main

import android.content.res.Configuration
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import io.hermesh.android.AppModel
import io.hermesh.android.DemoService
import io.hermesh.android.LocalModel
import io.hermesh.android.ui.Themed
import io.hermesh.sessions.Reminder
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.time.Instant

@RunWith(AndroidJUnit4::class)
class RemindersViewTest {
    @get:Rule val compose = createComposeRule()

    /** One card is in front of the others, and the line over them lists all; closed, a card makes room for the next. */
    @Test fun oneInFrontOfTheOthers() {
        show(screenHeight = 800) { RemindersView() }
        shows(listOf("run-demo-task", "reminders-all"), not = listOf("verify-pairing"))
        compose.onNodeWithTag("reminders-all").performClick()
        shows(listOf("run-demo-task", "verify-pairing"), not = emptyList())
        // Closed, it leaves; the one left needs no line over it.
        compose.onNodeWithTag("verify-pairing-close").performClick()
        shows(listOf("run-demo-task"), not = listOf("verify-pairing", "reminders-all"))
    }

    /** A card that is leaving takes no taps: they are meant for what comes in its place. */
    @Test fun aLeavingCardTakesNoTaps() {
        val model = show(screenHeight = 800) { RemindersView() }
        shows(listOf("run-demo-task", "reminders-all"), not = listOf("verify-pairing"))
        compose.mainClock.autoAdvance = false
        compose.runOnUiThread { model.putOff += Reminder.Demo.id to Instant.now() }
        shows(listOf("run-demo-task", "verify-pairing"), not = emptyList()) { compose.mainClock.advanceTimeByFrame() }
        compose.onNodeWithTag("run-demo-task").assertIsNotEnabled()
        compose.onNodeWithTag("verify-pairing").assertIsEnabled()
    }

    /** On a phone on its side the menu is low, and the sessions': the reminders are a button beside the account until it lists them. */
    @Test fun aButtonWhereTheMenuIsLow() {
        show(screenHeight = 400) { DrawerView() }
        shows(listOf("reminders-all"), not = listOf("run-demo-task", "verify-pairing"))
        val button = compose.onNodeWithTag("reminders-all").getBoundsInRoot()
        val account = compose.onNodeWithTag("account").getBoundsInRoot()
        assertTrue("$button beside $account", button.left > account.right && button.top >= account.top && button.bottom <= account.bottom)
        compose.onNodeWithTag("reminders-all").performClick()
        shows(listOf("run-demo-task", "verify-pairing"), not = emptyList())
        compose.onNodeWithTag("reminders-all").performClick()
        shows(listOf("reminders-all"), not = listOf("run-demo-task", "verify-pairing"))
    }

    /** The sample workspace's menu, open, on a screen this high (dp). */
    private fun show(screenHeight: Int, content: @Composable () -> Unit): AppModel {
        val model = compose.runOnUiThread { AppModel(DemoService()).also { it.drawerOpen = true } }
        compose.setContent {
            LaunchedEffect(Unit) { model.start() }
            val screen = Configuration(LocalConfiguration.current).apply { screenHeightDp = screenHeight }
            CompositionLocalProvider(LocalModel provides model, LocalConfiguration provides screen) { Themed(dark = false) { content() } }
        }
        return model
    }

    private fun there(tag: String) = compose.onAllNodesWithTag(tag).fetchSemanticsNodes().isNotEmpty()
    private fun shows(shown: List<String>, not: List<String>, meanwhile: () -> Unit = {}) =
        compose.waitUntil("$shown shown, not $not", 10_000) { meanwhile(); shown.all(::there) && not.none(::there) }
}
