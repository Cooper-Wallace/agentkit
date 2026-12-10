import type {
  CaffeineState,
  CaffeineStatusResponse,
  StateTransitionEvent,
} from '../types/state.js';
import type { StreamConnectionState } from '../api/stream.js';
import { PulseRing } from './PulseRing.js';

export interface TrayDashboardActions {
  onForceAwake?: (duration: string) => void;
  onReleaseLock?: () => void;
}

export interface TrayDashboardOptions {
  onAction?: TrayDashboardActions;
}

const STATE_CLASSES: CaffeineState[] = ['active', 'cooldown', 'override', 'idle', 'approval'];

const FORCE_AWAKE_PRESETS: ReadonlyArray<{ label: string; duration: string; className: string }> = [
  { label: '30m', duration: '30m', className: 'btn-preset-30m' },
  { label: '1h', duration: '1h', className: 'btn-preset-1h' },
  { label: '2h', duration: '2h', className: 'btn-preset-2h' },
  { label: 'Indefinite', duration: '', className: 'btn-preset-indefinite' },
];

export function formatStateLabel(state: CaffeineState): string {
  switch (state) {
    case 'active':
      return 'ACTIVE';
    case 'cooldown':
      return 'COOLDOWN';
    case 'override':
      return 'OVERRIDE';
    case 'approval':
      return 'WAITING_APPROVAL';
    case 'idle':
    default:
      return 'IDLE';
  }
}

export function formatDuration(totalSeconds: number): string {
  const secs = Math.max(0, Math.ceil(totalSeconds));
  const hours = Math.floor(secs / 3600);
  const mins = Math.floor((secs % 3600) / 60);
  const remSecs = secs % 60;
  if (hours > 0) {
    return `${hours}h ${mins}m ${remSecs}s`;
  }
  if (mins > 0) {
    return `${mins}m ${remSecs}s`;
  }
  return `${remSecs}s`;
}

function formatTimestamp(ts: string): string {
  if (!ts) return '--:--:--';
  const d = new Date(ts);
  if (Number.isNaN(d.getTime())) return ts;
  const hh = String(d.getHours()).padStart(2, '0');
  const mm = String(d.getMinutes()).padStart(2, '0');
  const ss = String(d.getSeconds()).padStart(2, '0');
  return `${hh}:${mm}:${ss}`;
}

function createCoffeeEmblem(): HTMLElement {
  const wrapper = document.createElement('span');
  wrapper.className = 'dashboard-emblem';
  wrapper.setAttribute('aria-hidden', 'true');

  if (typeof document.createElementNS === 'function') {
    const svgNS = 'http://www.w3.org/2000/svg';
    const svg = document.createElementNS(svgNS, 'svg');
    svg.setAttribute('width', '22');
    svg.setAttribute('height', '22');
    svg.setAttribute('viewBox', '0 0 24 24');
    svg.setAttribute('fill', 'none');
    svg.setAttribute('stroke', 'currentColor');
    svg.setAttribute('stroke-width', '2');
    svg.setAttribute('stroke-linecap', 'round');
    svg.setAttribute('stroke-linejoin', 'round');

    const paths = [
      'M17 8h1a4 4 0 1 1 0 8h-1',
      'M3 8h14v9a4 4 0 0 1-4 4H7a4 4 0 0 1-4-4Z',
      'M6 2v2',
      'M10 2v2',
      'M14 2v2',
    ];
    for (const d of paths) {
      const path = document.createElementNS(svgNS, 'path');
      path.setAttribute('d', d);
      svg.appendChild(path);
    }
    wrapper.appendChild(svg as unknown as HTMLElement);
  } else {
    wrapper.textContent = '☕';
  }

  return wrapper;
}

function clearChildren(el: HTMLElement): void {
  while (el.firstChild) {
    el.removeChild(el.firstChild);
  }
}

export class TrayDashboard {
  public readonly element: HTMLElement;
  public readonly pulseRing: PulseRing;

  public readonly stateBadgeElement: HTMLElement;
  public readonly lockStatusElement: HTMLElement;
  public readonly inhibitorElement: HTMLElement;
  public readonly sseBadgeElement: HTMLElement;

  public readonly errorBannerElement: HTMLElement;
  public readonly warningsBannerElement: HTMLElement;
  public readonly countdownBannerElement: HTMLElement;
  public readonly countdownLabelElement: HTMLElement;
  public readonly countdownValueElement: HTMLElement;
  public readonly countdownBarFillElement: HTMLElement;

  public readonly presetButtons: Map<string, HTMLButtonElement> = new Map();
  public readonly releaseLockBtn: HTMLButtonElement;

  public readonly leasesCountElement: HTMLElement;
  public readonly leasesContainerElement: HTMLElement;
  public readonly hardwareGridElement: HTMLElement;
  public readonly historyListElement: HTMLElement;

  public currentStatus?: CaffeineStatusResponse;
  public currentHistory: StateTransitionEvent[] = [];

  private readonly onAction: TrayDashboardActions;
  private cooldownMaxSeconds = 45;
  private overrideMaxSeconds = 0;

  constructor(options: TrayDashboardOptions = {}) {
    this.onAction = options.onAction ?? {};
    this.pulseRing = new PulseRing('idle');

    this.element = document.createElement('div');
    this.element.className = 'tray-dashboard state-idle';
    this.element.setAttribute('data-state', 'idle');

    // 1. Header Card
    const header = document.createElement('header');
    header.className = 'glass-card dashboard-header';

    const headerLeft = document.createElement('div');
    headerLeft.className = 'dashboard-header-left';

    const titleRow = document.createElement('div');
    titleRow.className = 'dashboard-title-row';
    titleRow.appendChild(createCoffeeEmblem());

    const title = document.createElement('h1');
    title.className = 'dashboard-title';
    title.textContent = 'AgentKit Caffeine';
    titleRow.appendChild(title);
    headerLeft.appendChild(titleRow);

    const metaRow = document.createElement('div');
    metaRow.className = 'dashboard-meta-row';

    this.lockStatusElement = document.createElement('span');
    this.lockStatusElement.className = 'dashboard-lock-status';
    this.lockStatusElement.textContent = 'UNLOCKED';

    this.inhibitorElement = document.createElement('span');
    this.inhibitorElement.className = 'dashboard-inhibitor';
    this.inhibitorElement.textContent = 'none';

    metaRow.appendChild(this.lockStatusElement);
    metaRow.appendChild(this.inhibitorElement);
    headerLeft.appendChild(metaRow);

    const headerRight = document.createElement('div');
    headerRight.className = 'dashboard-header-right';

    const stateCluster = document.createElement('div');
    stateCluster.className = 'dashboard-state-cluster';
    stateCluster.appendChild(this.pulseRing.render());

    this.stateBadgeElement = document.createElement('span');
    this.stateBadgeElement.className = 'dashboard-state-badge';
    this.stateBadgeElement.textContent = 'IDLE';
    stateCluster.appendChild(this.stateBadgeElement);

    this.sseBadgeElement = document.createElement('span');
    this.sseBadgeElement.className = 'dashboard-sse-badge sse-offline';
    this.sseBadgeElement.textContent = 'Offline';

    headerRight.appendChild(stateCluster);
    headerRight.appendChild(this.sseBadgeElement);

    header.appendChild(headerLeft);
    header.appendChild(headerRight);
    this.element.appendChild(header);

    // 2. Error / Offline Banner (hidden by default)
    this.errorBannerElement = document.createElement('div');
    this.errorBannerElement.className = 'dashboard-error-banner';
    this.errorBannerElement.style.display = 'none';
    this.element.appendChild(this.errorBannerElement);

    // 3. Hardware Safety Warnings Banner (hidden unless circuit breaker tripped)
    this.warningsBannerElement = document.createElement('section');
    this.warningsBannerElement.className = 'glass-card dashboard-warnings-banner';
    this.warningsBannerElement.style.display = 'none';
    this.element.appendChild(this.warningsBannerElement);

    // 4. Countdown Banner (visible during cooldown or timed override)
    this.countdownBannerElement = document.createElement('section');
    this.countdownBannerElement.className = 'glass-card dashboard-countdown-banner';
    this.countdownBannerElement.style.display = 'none';

    const countdownTop = document.createElement('div');
    countdownTop.className = 'countdown-header-row';

    this.countdownLabelElement = document.createElement('span');
    this.countdownLabelElement.className = 'countdown-label';
    this.countdownLabelElement.textContent = 'Cooldown Buffer';

    this.countdownValueElement = document.createElement('span');
    this.countdownValueElement.className = 'countdown-remaining';
    this.countdownValueElement.textContent = '0s';

    countdownTop.appendChild(this.countdownLabelElement);
    countdownTop.appendChild(this.countdownValueElement);

    const progressTrack = document.createElement('div');
    progressTrack.className = 'cooldown-bar';
    this.countdownBarFillElement = document.createElement('div');
    this.countdownBarFillElement.className = 'cooldown-bar-fill';
    this.countdownBarFillElement.style.width = '0%';
    progressTrack.appendChild(this.countdownBarFillElement);

    this.countdownBannerElement.appendChild(countdownTop);
    this.countdownBannerElement.appendChild(progressTrack);
    this.element.appendChild(this.countdownBannerElement);

    // 5. Quick Controls Card
    const controlsCard = document.createElement('section');
    controlsCard.className = 'glass-card dashboard-controls-card';

    const controlsHeader = document.createElement('div');
    controlsHeader.className = 'section-header';
    const controlsTitle = document.createElement('h2');
    controlsTitle.className = 'section-title';
    controlsTitle.textContent = 'Quick Controls';
    const controlsSubtitle = document.createElement('span');
    controlsSubtitle.className = 'section-subtitle';
    controlsSubtitle.textContent = 'Force Awake';
    controlsHeader.appendChild(controlsTitle);
    controlsHeader.appendChild(controlsSubtitle);
    controlsCard.appendChild(controlsHeader);

    const controlsRow = document.createElement('div');
    controlsRow.className = 'controls-row';

    const presetsGroup = document.createElement('div');
    presetsGroup.className = 'preset-buttons';

    for (const preset of FORCE_AWAKE_PRESETS) {
      const btn = document.createElement('button') as HTMLButtonElement;
      btn.type = 'button';
      btn.className = `action-btn preset-btn ${preset.className}`;
      btn.textContent = preset.label;
      btn.setAttribute('data-duration', preset.duration);
      btn.addEventListener('click', (e) => {
        e?.stopPropagation?.();
        this.onAction.onForceAwake?.(preset.duration);
      });
      this.presetButtons.set(preset.duration, btn);
      presetsGroup.appendChild(btn);
    }

    this.releaseLockBtn = document.createElement('button') as HTMLButtonElement;
    this.releaseLockBtn.type = 'button';
    this.releaseLockBtn.className = 'action-btn btn-release-lock';
    this.releaseLockBtn.textContent = 'Release Lock';
    this.releaseLockBtn.setAttribute('disabled', 'true');
    this.releaseLockBtn.addEventListener('click', (e) => {
      e?.stopPropagation?.();
      this.onAction.onReleaseLock?.();
    });

    controlsRow.appendChild(presetsGroup);
    controlsRow.appendChild(this.releaseLockBtn);
    controlsCard.appendChild(controlsRow);
    this.element.appendChild(controlsCard);

    // 6. Active Agent Leases Card
    const leasesCard = document.createElement('section');
    leasesCard.className = 'glass-card dashboard-leases-card';

    const leasesHeader = document.createElement('div');
    leasesHeader.className = 'section-header';
    const leasesTitle = document.createElement('h2');
    leasesTitle.className = 'section-title';
    leasesTitle.textContent = 'Active Agent Leases';
    this.leasesCountElement = document.createElement('span');
    this.leasesCountElement.className = 'count-pill leases-count';
    this.leasesCountElement.textContent = '0';
    leasesHeader.appendChild(leasesTitle);
    leasesHeader.appendChild(this.leasesCountElement);
    leasesCard.appendChild(leasesHeader);

    this.leasesContainerElement = document.createElement('div');
    this.leasesContainerElement.className = 'leases-list dashboard-leases-container';
    leasesCard.appendChild(this.leasesContainerElement);
    this.element.appendChild(leasesCard);

    // 7. Hardware Telemetry Card
    const hardwareCard = document.createElement('section');
    hardwareCard.className = 'glass-card dashboard-hardware-card';

    const hardwareHeader = document.createElement('div');
    hardwareHeader.className = 'section-header';
    const hardwareTitle = document.createElement('h2');
    hardwareTitle.className = 'section-title';
    hardwareTitle.textContent = 'Hardware Telemetry';
    hardwareHeader.appendChild(hardwareTitle);
    hardwareCard.appendChild(hardwareHeader);

    this.hardwareGridElement = document.createElement('div');
    this.hardwareGridElement.className = 'telemetry-grid dashboard-hardware-grid';
    hardwareCard.appendChild(this.hardwareGridElement);
    this.element.appendChild(hardwareCard);

    // 8. Recent Transitions History Card
    const historyCard = document.createElement('section');
    historyCard.className = 'glass-card dashboard-history-card';

    const historyHeader = document.createElement('div');
    historyHeader.className = 'section-header';
    const historyTitle = document.createElement('h2');
    historyTitle.className = 'section-title';
    historyTitle.textContent = 'Recent Transitions';
    historyHeader.appendChild(historyTitle);
    historyCard.appendChild(historyHeader);

    this.historyListElement = document.createElement('div');
    this.historyListElement.className = 'history-list dashboard-history-list';
    historyCard.appendChild(this.historyListElement);
    this.element.appendChild(historyCard);

    // Render initial empty sections
    this.renderLeases([]);
    this.renderHardware(undefined);
    this.renderHistory([]);
  }

  public setConnectionState(state: StreamConnectionState): void {
    this.sseBadgeElement.classList.remove('sse-live', 'sse-reconnecting', 'sse-offline');
    if (state === 'live') {
      this.sseBadgeElement.classList.add('sse-live');
      this.sseBadgeElement.textContent = 'Live';
    } else if (state === 'reconnecting' || state === 'connecting') {
      this.sseBadgeElement.classList.add('sse-reconnecting');
      this.sseBadgeElement.textContent = 'Reconnecting';
    } else {
      this.sseBadgeElement.classList.add('sse-offline');
      this.sseBadgeElement.textContent = 'Offline';
    }
  }

  public setError(message: string | null): void {
    if (message && message.trim()) {
      this.errorBannerElement.textContent = message;
      this.errorBannerElement.style.display = 'flex';
    } else {
      this.errorBannerElement.textContent = '';
      this.errorBannerElement.style.display = 'none';
    }
  }

  public update(status: CaffeineStatusResponse): void {
    this.updateStatus(status);
  }

  public updateStatus(status: CaffeineStatusResponse): void {
    this.currentStatus = status;

    // 1. Update state classes and header
    for (const s of STATE_CLASSES) {
      this.element.classList.remove(`state-${s}`);
    }
    this.element.classList.add(`state-${status.state}`);
    this.element.setAttribute('data-state', status.state);

    this.pulseRing.update(status.state, this.element);
    this.stateBadgeElement.textContent = formatStateLabel(status.state);

    this.lockStatusElement.textContent = status.lock_held ? 'SLEEP LOCKED' : 'UNLOCKED';
    if (status.lock_held) {
      this.lockStatusElement.classList.add('locked');
    } else {
      this.lockStatusElement.classList.remove('locked');
    }

    this.inhibitorElement.textContent = status.active_inhibitor || 'none';

    // 2. Update Quick Controls state
    const isIdleUnlocked = status.state === 'idle' && !status.lock_held;
    if (isIdleUnlocked) {
      this.releaseLockBtn.setAttribute('disabled', 'true');
    } else {
      this.releaseLockBtn.removeAttribute('disabled');
    }

    for (const btn of this.presetButtons.values()) {
      if (status.state === 'override') {
        btn.classList.add('override-active');
      } else {
        btn.classList.remove('override-active');
      }
    }

    // 3. Update Hardware Safety Warnings Banner
    this.renderWarnings(status);

    // 4. Update Countdown Banner
    this.renderCountdown(status);

    // 5. Update Active Agent Leases
    this.renderLeases(status.active_leases);

    // 6. Update Hardware Telemetry
    this.renderHardware(status.hardware);
  }

  public updateHistory(history: StateTransitionEvent[]): void {
    this.currentHistory = Array.isArray(history) ? history : [];
    this.renderHistory(this.currentHistory);
  }

  private renderWarnings(status: CaffeineStatusResponse): void {
    clearChildren(this.warningsBannerElement);
    const cb = status.circuit_breakers;
    const isTripped = Boolean(
      cb && (cb.tripped || cb.battery_tripped || cb.thermal_tripped || cb.lid_tripped || cb.ceiling_tripped)
    );

    if (!isTripped || !cb) {
      this.warningsBannerElement.style.display = 'none';
      return;
    }

    this.warningsBannerElement.style.display = 'flex';

    const titleRow = document.createElement('div');
    titleRow.className = 'warnings-title-row';
    const title = document.createElement('span');
    title.className = 'warnings-title';
    title.textContent = 'Hardware Safety Warning';
    titleRow.appendChild(title);
    this.warningsBannerElement.appendChild(titleRow);

    if (cb.reason) {
      const reasonEl = document.createElement('div');
      reasonEl.className = 'warning-reason';
      reasonEl.textContent = cb.reason;
      this.warningsBannerElement.appendChild(reasonEl);
    }

    const badgesRow = document.createElement('div');
    badgesRow.className = 'warnings-badges';

    if (cb.battery_tripped) {
      const badge = document.createElement('span');
      badge.className = 'circuit-breaker-warning breaker-battery';
      badge.textContent = 'Battery Critical (≤ 10%)';
      badgesRow.appendChild(badge);
    }
    if (cb.thermal_tripped) {
      const badge = document.createElement('span');
      badge.className = 'circuit-breaker-warning breaker-thermal';
      badge.textContent = 'Thermal Ceiling (> 92°C)';
      badgesRow.appendChild(badge);
    }
    if (cb.lid_tripped) {
      const badge = document.createElement('span');
      badge.className = 'circuit-breaker-warning breaker-lid';
      badge.textContent = 'Laptop Lid Closed';
      badgesRow.appendChild(badge);
    }
    if (cb.ceiling_tripped) {
      const badge = document.createElement('span');
      badge.className = 'circuit-breaker-warning breaker-ceiling';
      badge.textContent = 'Runaway Ceiling (4h)';
      badgesRow.appendChild(badge);
    }
    if (
      cb.tripped &&
      !cb.battery_tripped &&
      !cb.thermal_tripped &&
      !cb.lid_tripped &&
      !cb.ceiling_tripped
    ) {
      const badge = document.createElement('span');
      badge.className = 'circuit-breaker-warning breaker-generic';
      badge.textContent = 'Circuit Breaker Tripped';
      badgesRow.appendChild(badge);
    }

    this.warningsBannerElement.appendChild(badgesRow);
  }

  private renderCountdown(status: CaffeineStatusResponse): void {
    const showCooldown = status.state === 'cooldown' || status.cooldown_remaining_seconds > 0;
    const showTimedOverride = status.state === 'override' && status.override_remaining_seconds > 0;

    if (showCooldown) {
      this.overrideMaxSeconds = 0;
      const remaining = Math.max(0, status.cooldown_remaining_seconds);
      if (remaining > this.cooldownMaxSeconds) {
        this.cooldownMaxSeconds = remaining;
      }
      const pct = this.cooldownMaxSeconds > 0
        ? Math.min(100, Math.max(0, (remaining / this.cooldownMaxSeconds) * 100))
        : 0;

      this.countdownBannerElement.style.display = 'flex';
      this.countdownLabelElement.textContent = 'Cooldown Buffer';
      this.countdownValueElement.textContent = `${Math.ceil(remaining)}s`;
      this.countdownBarFillElement.style.width = `${pct}%`;
      return;
    }

    if (showTimedOverride) {
      this.cooldownMaxSeconds = 45;
      const remaining = Math.max(0, status.override_remaining_seconds);
      if (remaining > this.overrideMaxSeconds) {
        this.overrideMaxSeconds = remaining;
      }
      const pct = this.overrideMaxSeconds > 0
        ? Math.min(100, Math.max(0, (remaining / this.overrideMaxSeconds) * 100))
        : 0;

      this.countdownBannerElement.style.display = 'flex';
      this.countdownLabelElement.textContent = 'Force Awake Override';
      const rounded = Math.ceil(remaining);
      this.countdownValueElement.textContent = `${rounded}s (${formatDuration(rounded)})`;
      this.countdownBarFillElement.style.width = `${pct}%`;
      return;
    }

    this.cooldownMaxSeconds = 45;
    this.overrideMaxSeconds = 0;
    this.countdownBannerElement.style.display = 'none';
  }

  private renderLeases(leases: CaffeineStatusResponse['active_leases']): void {
    clearChildren(this.leasesContainerElement);
    const items = Array.isArray(leases) ? leases : [];
    this.leasesCountElement.textContent = String(items.length);

    if (items.length === 0) {
      const empty = document.createElement('div');
      empty.className = 'empty-leases';
      empty.textContent = 'No active agent leases';
      this.leasesContainerElement.appendChild(empty);
      return;
    }

    for (const lease of items) {
      const row = document.createElement('div');
      row.className = 'lease-item';

      const topLine = document.createElement('div');
      topLine.className = 'lease-top-line';

      const modelBadge = document.createElement('span');
      modelBadge.className = 'lease-badge lease-model';
      modelBadge.textContent = lease.model || 'agent';

      const sessionEl = document.createElement('span');
      sessionEl.className = 'lease-session-id';
      sessionEl.textContent = lease.session_id;

      const stateEl = document.createElement('span');
      stateEl.className = 'lease-state';
      stateEl.textContent = lease.state;

      topLine.appendChild(modelBadge);
      topLine.appendChild(sessionEl);
      topLine.appendChild(stateEl);
      row.appendChild(topLine);

      if (lease.description) {
        const taskEl = document.createElement('div');
        taskEl.className = 'lease-task';
        taskEl.textContent = lease.description;
        row.appendChild(taskEl);
      }

      this.leasesContainerElement.appendChild(row);
    }
  }

  private renderHardware(hardware?: CaffeineStatusResponse['hardware']): void {
    clearChildren(this.hardwareGridElement);

    if (!hardware) {
      const empty = document.createElement('div');
      empty.className = 'empty-hardware';
      empty.textContent = 'Hardware telemetry unavailable';
      this.hardwareGridElement.appendChild(empty);
      return;
    }

    // Battery tile
    const batTile = document.createElement('div');
    batTile.className = 'telemetry-item telemetry-battery-item';
    const batLabel = document.createElement('span');
    batLabel.className = 'telemetry-label';
    batLabel.textContent = 'Battery';
    const batValue = document.createElement('span');
    batValue.className = 'telemetry-value hardware-battery';
    if (hardware.has_battery === false) {
      batValue.textContent = 'AC Power (No Battery)';
    } else if (hardware.battery_percent !== undefined) {
      const chargeLabel = hardware.is_charging ? 'Charging' : 'Discharging';
      batValue.textContent = `${hardware.battery_percent}% (${chargeLabel})`;
    } else {
      batValue.textContent = 'Unavailable';
    }
    batTile.appendChild(batLabel);
    batTile.appendChild(batValue);
    this.hardwareGridElement.appendChild(batTile);

    // CPU Temp tile
    const tempTile = document.createElement('div');
    tempTile.className = 'telemetry-item telemetry-temp-item';
    const tempLabel = document.createElement('span');
    tempLabel.className = 'telemetry-label';
    tempLabel.textContent = 'CPU Temp';
    const tempValue = document.createElement('span');
    tempValue.className = 'telemetry-value hardware-temp';
    if (hardware.cpu_temp_c !== undefined) {
      tempValue.textContent = `${hardware.cpu_temp_c}°C`;
      if (hardware.cpu_temp_c >= 85) {
        tempValue.classList.add('telemetry-warn');
      }
    } else {
      tempValue.textContent = 'Unavailable';
    }
    tempTile.appendChild(tempLabel);
    tempTile.appendChild(tempValue);
    this.hardwareGridElement.appendChild(tempTile);

    // Lid Status tile
    const lidTile = document.createElement('div');
    lidTile.className = 'telemetry-item telemetry-lid-item';
    const lidLabel = document.createElement('span');
    lidLabel.className = 'telemetry-label';
    lidLabel.textContent = 'Laptop Lid';
    const lidValue = document.createElement('span');
    lidValue.className = 'telemetry-value hardware-lid';
    if (hardware.has_lid === false) {
      lidValue.textContent = 'N/A (Desktop)';
    } else if (hardware.lid_closed !== undefined) {
      lidValue.textContent = hardware.lid_closed ? 'Closed' : 'Open';
    } else {
      lidValue.textContent = 'Unavailable';
    }
    lidTile.appendChild(lidLabel);
    lidTile.appendChild(lidValue);
    this.hardwareGridElement.appendChild(lidTile);
  }

  private renderHistory(history: StateTransitionEvent[]): void {
    clearChildren(this.historyListElement);

    if (!history || history.length === 0) {
      const empty = document.createElement('div');
      empty.className = 'empty-history';
      empty.textContent = 'No recent transitions';
      this.historyListElement.appendChild(empty);
      return;
    }

    // Show newest transitions first if chronological, or preserve order?
    // Go GetHistory returns chronological slice; reversing displays most recent first.
    // Let's display most recent first without mutating input array.
    const entries = [...history].reverse();

    for (const entry of entries) {
      const item = document.createElement('div');
      item.className = 'history-item';

      const ts = document.createElement('span');
      ts.className = 'history-timestamp';
      ts.textContent = formatTimestamp(entry.timestamp);
      if (entry.timestamp) {
        ts.setAttribute('title', entry.timestamp);
      }

      const transition = document.createElement('span');
      transition.className = 'history-transition';
      transition.textContent = `${formatStateLabel(entry.from)} -> ${formatStateLabel(entry.to)}`;

      const reason = document.createElement('span');
      reason.className = 'history-reason';
      reason.textContent = entry.reason || 'state transition';

      item.appendChild(ts);
      item.appendChild(transition);
      item.appendChild(reason);
      this.historyListElement.appendChild(item);
    }
  }
}
