package app.fullcontrol.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowRight
import androidx.compose.material.icons.rounded.ChevronLeft
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

/** A whole screen: optional "‹ Back" link, a big bold title with room for buttons, then a scrolling list. */
@Composable
fun Page(
    title: String,
    modifier: Modifier = Modifier,
    back: String? = null,
    onBack: () -> Unit = {},
    trailing: @Composable RowScope.() -> Unit = {},
    content: LazyListScope.() -> Unit,
) {
    Column(modifier.fillMaxSize().background(MaterialTheme.colorScheme.background).statusBarsPadding()) {
        if (back != null) BackButton(back, onBack)
        LargeTitle(title, trailing = trailing)
        LazyColumn(
            Modifier.fillMaxSize(),
            contentPadding = PaddingValues(bottom = WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding() + 32.dp),
        ) { content() }
    }
}

@Composable
fun LargeTitle(title: String, modifier: Modifier = Modifier, trailing: @Composable RowScope.() -> Unit = {}) {
    Row(
        modifier.fillMaxWidth().padding(start = 20.dp, end = 8.dp, top = 8.dp, bottom = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(title, Modifier.weight(1f), style = MaterialTheme.typography.displayMedium, maxLines = 1)
        trailing()
    }
}

/** "‹ PCs": the way back from a pushed screen. */
@Composable
fun BackButton(label: String, onClick: () -> Unit) {
    Row(
        Modifier.padding(start = 6.dp, top = 4.dp).clip(RoundedCornerShape(10.dp)).clickable(onClick = onClick)
            .padding(horizontal = 6.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(Icons.Rounded.ChevronLeft, null, tint = Hue.accent, modifier = Modifier.size(28.dp))
        Text(label, style = MaterialTheme.typography.bodyLarge, color = Hue.accent)
    }
}

@Composable
fun SectionHeader(text: String, modifier: Modifier = Modifier) =
    Text(
        text.uppercase(), modifier.padding(start = 20.dp, end = 20.dp, top = 22.dp, bottom = 7.dp),
        style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
    )

@Composable
fun FooterText(text: String, modifier: Modifier = Modifier) =
    Text(
        text, modifier.padding(start = 20.dp, end = 20.dp, top = 7.dp),
        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
    )

/** An inset rounded card: one group of a grouped list. */
@Composable
fun Grouped(modifier: Modifier = Modifier, content: @Composable ColumnScope.() -> Unit) =
    Surface(
        modifier.fillMaxWidth().padding(horizontal = 16.dp), shape = MaterialTheme.shapes.medium,
        color = MaterialTheme.colorScheme.surfaceContainer,
    ) { Column(content = content) }

/** The hairline between rows, inset from the left. */
@Composable
fun Hairline(startIndent: Dp = 58.dp) =
    HorizontalDivider(Modifier.padding(start = startIndent), thickness = 0.5.dp, color = MaterialTheme.colorScheme.outlineVariant)

/** A coloured rounded square with a white symbol, used as an icon badge. */
@Composable
fun Squircle(icon: ImageVector, color: Color, size: Dp = 30.dp) {
    Box(Modifier.size(size).clip(RoundedCornerShape(size * 0.26f)).background(color), contentAlignment = Alignment.Center) {
        Icon(icon, null, tint = Color.White, modifier = Modifier.size(size * 0.6f))
    }
}

@Composable
fun Chevron() =
    Icon(Icons.AutoMirrored.Rounded.KeyboardArrowRight, null, tint = MaterialTheme.colorScheme.outline, modifier = Modifier.size(22.dp))

@Composable
fun StatusDot(color: Color, size: Dp = 10.dp) = Box(Modifier.size(size).background(color, CircleShape))

/** One line in a grouped list: optional badge, a title with an optional second line, and something on the right. */
@Composable
fun ListRow(
    title: String,
    modifier: Modifier = Modifier,
    subtitle: String? = null,
    titleColor: Color = Color.Unspecified,
    enabled: Boolean = true,
    onClick: (() -> Unit)? = null,
    leading: (@Composable () -> Unit)? = null,
    trailing: (@Composable () -> Unit)? = null,
) {
    Row(
        modifier.fillMaxWidth()
            .then(if (onClick != null && enabled) Modifier.clickable(onClick = onClick) else Modifier)
            .padding(horizontal = 16.dp, vertical = 11.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (leading != null) {
            leading()
            Spacer(Modifier.width(12.dp))
        }
        Column(Modifier.weight(1f)) {
            Text(
                title, style = MaterialTheme.typography.bodyLarge, maxLines = 1,
                color = if (!enabled) MaterialTheme.colorScheme.outline else titleColor,
            )
            if (subtitle != null) {
                Text(
                    subtitle, style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 2,
                )
            }
        }
        if (trailing != null) {
            Spacer(Modifier.width(8.dp))
            trailing()
        }
    }
}

/** A "key: value" line for read-only facts. */
@Composable
fun InfoRow(label: String, value: String, valueColor: Color = Color.Unspecified) =
    ListRow(
        title = label,
        trailing = {
            Text(value, style = MaterialTheme.typography.bodyLarge, color = if (valueColor == Color.Unspecified) MaterialTheme.colorScheme.onSurfaceVariant else valueColor)
        },
    )


@Composable
fun PrimaryButton(text: String, onClick: () -> Unit, modifier: Modifier = Modifier, enabled: Boolean = true) =
    androidx.compose.material3.Button(
        onClick, modifier.fillMaxWidth().padding(horizontal = 16.dp).height(50.dp),
        enabled = enabled, shape = RoundedCornerShape(14.dp),
    ) { Text(text, style = MaterialTheme.typography.titleMedium) }

/** A borderless text field for use inside a [Grouped] card. */
@Composable
fun Field(
    value: String, onChange: (String) -> Unit, label: String,
    modifier: Modifier = Modifier,
    keyboardOptions: androidx.compose.foundation.text.KeyboardOptions = androidx.compose.foundation.text.KeyboardOptions.Default,
    mono: Boolean = false,
    singleLine: Boolean = true,
    keyboardActions: androidx.compose.foundation.text.KeyboardActions = androidx.compose.foundation.text.KeyboardActions.Default,
) = androidx.compose.material3.TextField(
    value, onChange, modifier.fillMaxWidth(),
    label = { Text(label) }, singleLine = singleLine, keyboardOptions = keyboardOptions, keyboardActions = keyboardActions,
    textStyle = if (mono) MaterialTheme.typography.bodyMedium.copy(fontFamily = androidx.compose.ui.text.font.FontFamily.Monospace) else MaterialTheme.typography.bodyLarge,
    colors = androidx.compose.material3.TextFieldDefaults.colors(
        focusedContainerColor = Color.Transparent, unfocusedContainerColor = Color.Transparent,
        focusedIndicatorColor = Color.Transparent, unfocusedIndicatorColor = Color.Transparent,
    ),
)
