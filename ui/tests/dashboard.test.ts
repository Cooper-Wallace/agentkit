import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';

// ---------------------------------------------------------------------------
// Hermetic DOM & EventSource Environment Mock
// ---------------------------------------------------------------------------

class MockClassList {
  private el: MockElement;
  public classes: Set<string> = new Set();

  constructor(el: MockElement) {
    this.el = el;
  }

  add(...classes: string[]): void {
    for (const c of classes) {
      if (c && typeof c === 'string') {
        c.split(/\s+/).filter(Boolean).forEach((cls) => this.classes.add(cls));
      }
    }
    this._sync();
  }

  remove(...classes: string[]): void {
    for (const c of classes) {
      if (c && typeof c === 'string') {
        c.split(/\s+/).filter(Boolean).forEach((cls) => this.classes.delete(cls));
      }
    }
    this._sync();
  }

  contains(cls: string): boolean {
    return this.classes.has(cls);
  }

  _sync(): void {
    this.el._className = Array.from(this.classes).join(' ');
  }
}

class MockElement {
  public tagName: string;
  public _className = '';
  public classList: MockClassList;
  public attributes: Map<string, string> = new Map();
  public children: MockElement[] = [];
  public parentElement: MockElement | null = null;
  public listeners: Map<string, Array<(e: any) => void>> = new Map();
  public style: Record<string, string> = {};
  public id = '';
  public type = '';
  public _textContent = '';
  public disabled = false;

  constructor(tagName = 'DIV') {
    this.tagName = tagName.toUpperCase();
    this.classList = new MockClassList(this);
  }

  get className(): string {
    return this._className;
  }

  set className(val: string) {
    this._className = val || '';
    this.classList.classes.clear();
    if (val) {
      val.split(/\s+/).filter(Boolean).forEach((c) => this.classList.classes.add(c));
    }
  }

  get textContent(): string {
    if (this.children.length === 0) return this._textContent;
    return this.children.map((c) => c.textContent).join('');
  }

  set textContent(val: string) {
    this._textContent = String(val);
    this.children = [];
  }

  appendChild<T extends MockElement>(child: T): T {
    child.parentElement = this;
    this.children.push(child);
    return child;
  }

  removeChild<T extends MockElement>(child: T): T {
    const idx = this.children.indexOf(child);
    if (idx !== -1) {
      this.children.splice(idx, 1);
      child.parentElement = null;
    }
    return child;
  }

  remove(): void {
    if (this.parentElement) {
      this.parentElement.removeChild(this);
    }
  }

  get firstChild(): MockElement | null {
    return this.children[0] || null;
  }

  setAttribute(name: string, value: string): void {
    this.attributes.set(name, String(value));
    if (name === 'id') this.id = String(value);
    if (name === 'class') this.className = String(value);
    if (name === 'disabled') this.disabled = true;
  }

  getAttribute(name: string): string | null {
    return this.attributes.has(name) ? this.attributes.get(name)! : null;
  }

  removeAttribute(name: string): void {
    this.attributes.delete(name);
    if (name === 'disabled') this.disabled = false;
  }

  hasAttribute(name: string): boolean {
    return this.attributes.has(name);
  }

  addEventListener(event: string, listener: (e: any) => void): void {
    if (!this.listeners.has(event)) {
      this.listeners.set(event, []);
    }
    this.listeners.get(event)!.push(listener);
  }

  removeEventListener(event: string, listener: (e: any) => void): void {
    if (!this.listeners.has(event)) return;
    this.listeners.set(
      event,
      this.listeners.get(event)!.filter((l) => l !== listener)
    );
  }

  dispatchEvent(event: any): boolean {
    const ev =
      typeof event === 'string'
        ? { type: event, target: this, currentTarget: this, stopPropagation: () => {} }
        : event;
    if (!ev.target) ev.target = this;
    if (!ev.currentTarget) ev.currentTarget = this;
    if (!ev.stopPropagation) ev.stopPropagation = () => {};
    const handlers = this.listeners.get(ev.type) || [];
    for (const h of handlers) {
      h(ev);
    }
    return true;
  }

  click(): void {
    if (this.disabled) return;
    this.dispatchEvent('click');
  }

  _matchesSingle(sel: string): boolean {
    if (sel === '*') return true;
    if (sel.startsWith('.')) {
      const classes = sel.slice(1).split('.');
      return classes.every((c) => this.classList.contains(c));
    }
    if (sel.startsWith('#')) return this.id === sel.slice(1);
    if (sel.startsWith('[') && sel.endsWith(']')) {
      const inside = sel.slice(1, -1);
      if (inside.includes('=')) {
        const [k, v] = inside.split('=').map((s) => s.trim().replace(/^['"]|['"]$/g, ''));
        return this.getAttribute(k) === v;
      }
      return this.hasAttribute(inside);
    }
    return this.tagName.toLowerCase() === sel.toLowerCase();
  }

  querySelectorAll(selector: string): MockElement[] {
    const parts = selector.trim().split(/\s+/);
    let current: MockElement[] = [];
    if (this._matchesSingle(parts[0])) {
      current.push(this);
    }
    this._collectDescendantsMatching(this, parts[0], current);

    for (let i = 1; i < parts.length; i++) {
      const next: MockElement[] = [];
      for (const el of current) {
        this._collectDescendantsMatching(el, parts[i], next);
      }
      current = next;
    }
    return current;
  }

  querySelector(selector: string): MockElement | null {
    const all = this.querySelectorAll(selector);
    return all.length > 0 ? all[0] : null;
  }

  private _collectDescendantsMatching(root: MockElement, sel: string, result: MockElement[]): void {
    for (const child of root.children) {
      if (child._matchesSingle(sel) && !result.includes(child)) {
        result.push(child);
      }
      this._collectDescendantsMatching(child, sel, result);
    }
  }
}

class MockDocument {
  public body: MockElement = new MockElement('BODY');

  createElement(tagName: string): MockElement {
    return new MockElement(tagName);
  }

  getElementById(id: string): MockElement | null {
    return this.body.querySelector(`#${id}`);
  }
}

class MockEventSource {
  public static instances: MockEventSource[] = [];
  public static autoOpen = true;
  public url: string;
  public readyState = 0;
  public onopen: (() => void) | null = null;
  public onmessage: ((ev: MessageEvent) => void) | null = null;
  public onerror: ((ev: any) => void) | null = null;
  private listeners: Map<string, ((ev: any) => void)[]> = new Map();

  constructor(url: string) {
    this.url = url;
    MockEventSource.instances.push(this);
    if (MockEventSource.autoOpen) {
      this.readyState = 1;
      setTimeout(() => {
        this.onopen?.();
      }, 0);
    }
  }

  triggerOpen() {
    this.readyState = 1;
    this.onopen?.();
  }

  addEventListener(type: string, listener: (ev: any) => void) {
    if (!this.listeners.has(type)) {
      this.listeners.set(type, []);
    }
    this.listeners.get(type)!.push(listener);
  }

  removeEventListener(type: string, listener: (ev: any) => void) {
    const list = this.listeners.get(type);
    if (list) {
      this.listeners.set(
        type,
        list.filter((l) => l !== listener)
      );
    }
  }

  dispatchEvent(type: string, data: any) {
    const event = { type, data: typeof data === 'string' ? data : JSON.stringify(data) };
    if (type === 'message' && this.onmessage) {
      this.onmessage(event as MessageEvent);
    }
    for (const h of this.listeners.get(type) || []) {
      h(event);
    }
  }

  close() {
    this.readyState = 2;
  }
}

const mockDoc = new MockDocument();
(globalThis as any).document = mockDoc;
(globalThis as any).HTMLElement = MockElement;
(globalThis as any).HTMLButtonElement = MockElement;
(globalThis as any).EventSource = MockEventSource as any;

const fetchMock = vi.fn();
(globalThis as any).fetch = fetchMock;

// ---------------------------------------------------------------------------
// Imports
// ---------------------------------------------------------------------------
import { mountCaffeineDashboard, TrayDashboard } from '../src/main.js';
import type { CaffeineStatusResponse } from '../src/types/state.js';

describe('TrayDashboard Component', () => {
  const activeStatus: CaffeineStatusResponse = {
    state: 'active',
    active_inhibitor: 'org.freedesktop.login1',
    lock_held: true,
    cooldown_remaining_seconds: 0,
    override_remaining_seconds: 0,
    active_leases: [
      {
        session_id: 'session-abc',
        model: 'gemini-3.8-flash',
        state: 'ACTIVE',
        description: 'Running integration suite',
      },
    ],
    hardware: {
      battery_percent: 84,
      is_charging: true,
      has_battery: true,
      cpu_temp_c: 51,
      lid_closed: false,
      has_lid: true,
    },
    circuit_breakers: {
      tripped: false,
      battery_tripped: false,
      thermal_tripped: false,
      lid_tripped: false,
      ceiling_tripped: false,
    },
  };

  it('renders header, controls, leases, telemetry, and empty history defaults', () => {
    const dash = new TrayDashboard();
    expect(dash.element.querySelector('.dashboard-title')?.textContent).toBe('AgentKit Caffeine');
    expect(dash.stateBadgeElement.textContent).toBe('IDLE');
    expect(dash.lockStatusElement.textContent).toBe('UNLOCKED');
    expect(dash.sseBadgeElement.textContent).toBe('Offline');
    expect(dash.releaseLockBtn.disabled).toBe(true);
    expect(dash.leasesContainerElement.querySelector('.empty-leases')?.textContent).toBe(
      'No active agent leases'
    );
    expect(dash.historyListElement.querySelector('.empty-history')?.textContent).toBe(
      'No recent transitions'
    );
  });

  it('updates header, leases, hardware telemetry, and release button across states', () => {
    const dash = new TrayDashboard();
    dash.updateStatus(activeStatus);

    expect(dash.element.classList.contains('state-active')).toBe(true);
    expect(dash.stateBadgeElement.textContent).toBe('ACTIVE');
    expect(dash.lockStatusElement.textContent).toBe('SLEEP LOCKED');
    expect(dash.inhibitorElement.textContent).toBe('org.freedesktop.login1');
    expect(dash.releaseLockBtn.disabled).toBe(false);
    expect(dash.leasesCountElement.textContent).toBe('1');
    expect(dash.element.querySelector('.lease-session-id')?.textContent).toBe('session-abc');
    expect(dash.element.querySelector('.lease-model')?.textContent).toBe('gemini-3.8-flash');
    expect(dash.element.querySelector('.lease-task')?.textContent).toBe('Running integration suite');
    expect(dash.element.querySelector('.hardware-battery')?.textContent).toBe('84% (Charging)');
    expect(dash.element.querySelector('.hardware-temp')?.textContent).toBe('51°C');
    expect(dash.element.querySelector('.hardware-lid')?.textContent).toBe('Open');

    dash.updateStatus({ ...activeStatus, state: 'approval' });
    expect(dash.stateBadgeElement.textContent).toBe('WAITING_APPROVAL');
  });

  it('shows countdown banner with progress bar during cooldown and timed override', () => {
    const dash = new TrayDashboard();

    // Cooldown state
    dash.updateStatus({
      ...activeStatus,
      state: 'cooldown',
      cooldown_remaining_seconds: 30,
      active_leases: [],
    });
    expect(dash.countdownBannerElement.style.display).toBe('flex');
    expect(dash.countdownLabelElement.textContent).toBe('Cooldown Buffer');
    expect(dash.countdownValueElement.textContent).toBe('30s');
    expect(dash.countdownBarFillElement.style.width).not.toBe('0%');

    // Timed override state
    dash.updateStatus({
      ...activeStatus,
      state: 'override',
      cooldown_remaining_seconds: 0,
      override_remaining_seconds: 1800,
    });
    expect(dash.countdownBannerElement.style.display).toBe('flex');
    expect(dash.countdownLabelElement.textContent).toBe('Force Awake Override');
    expect(dash.countdownValueElement.textContent).toContain('1800s');

    // Indefinite override hides countdown banner
    dash.updateStatus({
      ...activeStatus,
      state: 'override',
      override_remaining_seconds: 0,
    });
    expect(dash.countdownBannerElement.style.display).toBe('none');
  });

  it('displays hardware safety warning banner with reason and tripped badges', () => {
    const dash = new TrayDashboard();

    dash.updateStatus(activeStatus);
    expect(dash.warningsBannerElement.style.display).toBe('none');

    dash.updateStatus({
      ...activeStatus,
      state: 'idle',
      lock_held: false,
      circuit_breakers: {
        tripped: true,
        reason: 'CPU temp 94.0°C exceeded 92.0°C safety ceiling',
        battery_tripped: false,
        thermal_tripped: true,
        lid_tripped: false,
        ceiling_tripped: false,
      },
    });

    expect(dash.warningsBannerElement.style.display).toBe('flex');
    expect(dash.warningsBannerElement.querySelector('.warning-reason')?.textContent).toBe(
      'CPU temp 94.0°C exceeded 92.0°C safety ceiling'
    );
    expect(dash.warningsBannerElement.querySelector('.breaker-thermal')).not.toBeNull();
    expect(dash.warningsBannerElement.querySelector('.breaker-battery')).toBeNull();
  });

  it('renders desktop hardware fallback when has_battery and has_lid are false', () => {
    const dash = new TrayDashboard();
    dash.updateStatus({
      ...activeStatus,
      hardware: {
        has_battery: false,
        has_lid: false,
        cpu_temp_c: 42,
      },
    });
    expect(dash.element.querySelector('.hardware-battery')?.textContent).toBe('AC Power (No Battery)');
    expect(dash.element.querySelector('.hardware-lid')?.textContent).toBe('N/A (Desktop)');
    expect(dash.element.querySelector('.hardware-temp')?.textContent).toBe('42°C');
  });

  it('renders transition history entries newest-first', () => {
    const dash = new TrayDashboard();
    dash.updateHistory([
      {
        timestamp: '2026-12-10T10:00:00Z',
        from: 'idle',
        to: 'active',
        reason: 'lease registered',
      },
      {
        timestamp: '2026-12-10T10:05:00Z',
        from: 'active',
        to: 'cooldown',
        reason: 'all leases completed',
      },
    ]);

    const items = dash.historyListElement.querySelectorAll('.history-item');
    expect(items).toHaveLength(2);
    expect(items[0].querySelector('.history-transition')?.textContent).toBe('ACTIVE -> COOLDOWN');
    expect(items[0].querySelector('.history-reason')?.textContent).toBe('all leases completed');
    expect(items[1].querySelector('.history-transition')?.textContent).toBe('IDLE -> ACTIVE');
  });
});

describe('mountCaffeineDashboard Integration', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    MockEventSource.instances = [];
    MockEventSource.autoOpen = true;
    mockDoc.body = new MockElement('BODY');

    fetchMock.mockImplementation(async (url: string) => {
      if (url.endsWith('/history')) {
        return new Response(
          JSON.stringify([
            {
              timestamp: '2026-12-10T11:00:00Z',
              from_state: 'IDLE',
              to_state: 'ACTIVE',
              reason: 'initial lease',
            },
          ]),
          { status: 200 }
        );
      }
      return new Response(
        JSON.stringify({
          state: 'IDLE',
          inhibited: false,
          leases: [],
          cooldown_remaining: 0,
          override_remaining: 0,
          hardware: {
            battery_percent: 90,
            battery_charging: true,
            has_battery: true,
            cpu_temp_c: 44,
            lid_closed: false,
            has_lid: true,
          },
          circuit_breakers: {
            tripped: false,
            battery_tripped: false,
            thermal_tripped: false,
            lid_tripped: false,
            ceiling_tripped: false,
          },
        }),
        { status: 200 }
      );
    });
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('fetches initial /status and /history and updates SSE connection badge', async () => {
    const container = mockDoc.createElement('div');
    const mounted = mountCaffeineDashboard(container as unknown as HTMLElement);

    expect(container.children.includes(mounted.dashboard.element as any)).toBe(true);

    await vi.waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith('http://127.0.0.1:18820/status', expect.anything());
      expect(fetchMock).toHaveBeenCalledWith('http://127.0.0.1:18820/history', expect.anything());
      expect(mounted.dashboard.historyListElement.querySelectorAll('.history-item')).toHaveLength(1);
    });

    const mockES = MockEventSource.instances[0];
    mockES.triggerOpen();
    expect(mounted.dashboard.sseBadgeElement.textContent).toBe('Live');
    expect(mounted.dashboard.sseBadgeElement.classList.contains('sse-live')).toBe(true);

    mockES.onerror?.(new Error('network blip'));
    expect(mounted.dashboard.sseBadgeElement.textContent).toBe('Reconnecting');
    expect(mounted.dashboard.sseBadgeElement.classList.contains('sse-reconnecting')).toBe(true);

    mounted.destroy();
    expect(mounted.dashboard.sseBadgeElement.textContent).toBe('Offline');
    expect(container.children.includes(mounted.dashboard.element as any)).toBe(false);
  });

  it('refreshes /history when SSE state_change event arrives', async () => {
    const container = mockDoc.createElement('div');
    const mounted = mountCaffeineDashboard(container as unknown as HTMLElement);

    await vi.waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith('http://127.0.0.1:18820/history', expect.anything());
    });

    const historyCallsBefore = fetchMock.mock.calls.filter((c) =>
      String(c[0]).endsWith('/history')
    ).length;

    const mockES = MockEventSource.instances[0];
    mockES.dispatchEvent('state_change', {
      state: 'ACTIVE',
      inhibited: true,
      leases: [{ session_id: 's1', agent_name: 'flash', task: 'build', state: 'ACTIVE' }],
    });

    await vi.waitFor(() => {
      const historyCallsAfter = fetchMock.mock.calls.filter((c) =>
        String(c[0]).endsWith('/history')
      ).length;
      expect(historyCallsAfter).toBeGreaterThan(historyCallsBefore);
    });

    expect(mounted.dashboard.stateBadgeElement.textContent).toBe('ACTIVE');
    mounted.destroy();
  });

  it('wires Force Awake presets (30m, 1h, 2h, Indefinite) and Release Lock buttons', async () => {
    const container = mockDoc.createElement('div');
    const mounted = mountCaffeineDashboard(container as unknown as HTMLElement);

    const overrideSpy = vi.spyOn(mounted.client, 'override').mockResolvedValue(true);
    const releaseSpy = vi.spyOn(mounted.client, 'releaseOverride').mockResolvedValue(true);
    const cancelSpy = vi.spyOn(mounted.client, 'cancel').mockResolvedValue(true);

    mounted.dashboard.presetButtons.get('30m')?.click();
    mounted.dashboard.presetButtons.get('1h')?.click();
    mounted.dashboard.presetButtons.get('2h')?.click();
    mounted.dashboard.presetButtons.get('')?.click();

    expect(overrideSpy).toHaveBeenNthCalledWith(1, '30m');
    expect(overrideSpy).toHaveBeenNthCalledWith(2, '1h');
    expect(overrideSpy).toHaveBeenNthCalledWith(3, '2h');
    expect(overrideSpy).toHaveBeenNthCalledWith(4, '');

    // When in override state, Release Lock calls releaseOverride()
    mounted.dashboard.updateStatus({
      state: 'override',
      active_inhibitor: 'systemd-inhibit',
      lock_held: true,
      cooldown_remaining_seconds: 0,
      override_remaining_seconds: 1800,
      active_leases: [],
    });
    mounted.dashboard.releaseLockBtn.click();
    expect(releaseSpy).toHaveBeenCalledTimes(1);

    // When in cooldown state, Release Lock calls cancel()
    mounted.dashboard.updateStatus({
      state: 'cooldown',
      active_inhibitor: 'systemd-inhibit',
      lock_held: true,
      cooldown_remaining_seconds: 25,
      override_remaining_seconds: 0,
      active_leases: [],
    });
    mounted.dashboard.releaseLockBtn.click();
    expect(cancelSpy).toHaveBeenCalledTimes(1);

    mounted.destroy();
  });

  it('guarded failure: safely degrades when daemon is offline or action request fails', async () => {
    fetchMock.mockRejectedValue(new Error('connect ECONNREFUSED 127.0.0.1:18820'));

    const container = mockDoc.createElement('div');
    const mounted = mountCaffeineDashboard(container as unknown as HTMLElement);

    await vi.waitFor(() => {
      expect(mounted.dashboard.stateBadgeElement.textContent).toBe('IDLE');
      expect(mounted.dashboard.errorBannerElement.style.display).toBe('flex');
      expect(mounted.dashboard.errorBannerElement.textContent).toContain('offline');
    });

    vi.spyOn(mounted.client, 'override').mockRejectedValueOnce(new Error('HTTP 500 write failed'));
    mounted.dashboard.presetButtons.get('30m')?.click();

    await vi.waitFor(() => {
      expect(mounted.dashboard.errorBannerElement.style.display).toBe('flex');
      expect(mounted.dashboard.errorBannerElement.textContent).toContain('HTTP 500 write failed');
    });

    mounted.destroy();
  });
});
