<script lang="ts">
  import { quickViews } from '../../lib/quickViews';
  import { SETTINGS_SECTIONS } from '../../lib/settingsNav';
  import Icon from './Icon.svelte';
  import SidebarProjects from './SidebarProjects.svelte';
  import SidebarViews from './SidebarViews.svelte';
  import ThemeSwitch from './ThemeSwitch.svelte';
  import { setThemePref, themePref } from '../../stores/layout';
  import {
    activeView,
    globalNav,
    quickFilter,
    selectNav,
    selectQuickView,
    selectSettingsSection,
    settingsSectionId
  } from '../../stores/location';
  import { projects, tasks, workspaces } from '../../stores/board';

  $: quickView = $activeView === 'archive' ? 'archived' : $quickFilter;
  $: views = quickViews($tasks);
</script>

<nav class="sidebar sidebar-left" aria-label="Navigation">
  <div class="sidebar-brand">
    <span class="sidebar-logo">F</span>
    <strong>Fleet</strong>
    <ThemeSwitch pref={$themePref} onChange={setThemePref} />
  </div>

  <div class="sidebar-rail">
    <button
      type="button"
      class="sidebar-rail-item"
      class:active={$globalNav === 'work'}
      on:click={() => selectNav('work')}
    >
      <Icon name="home" size={16} /> Work
    </button>
    <button
      type="button"
      class="sidebar-rail-item"
      class:active={$globalNav === 'settings'}
      on:click={() => selectNav('settings')}
    >
      <Icon name="gear" size={16} /> Settings
    </button>
  </div>

  {#if $globalNav === 'settings'}
    <div class="sidebar-section">
      <p class="sidebar-section-title">Settings</p>
      <SidebarViews
        items={SETTINGS_SECTIONS}
        activeId={$settingsSectionId}
        onSelect={selectSettingsSection}
      />
    </div>
  {:else if $globalNav === 'work'}
    <SidebarProjects />

    <div class="sidebar-section">
      <p class="sidebar-section-title">Views</p>
      <SidebarViews items={views} activeId={quickView} onSelect={selectQuickView} />
    </div>
  {/if}

  <p class="sidebar-footer">
    {#if $globalNav === 'settings'}
      Settings
    {:else}
      {$workspaces.length} workspaces &middot; {$projects.length} projects
    {/if}
  </p>
</nav>

<style>
  .sidebar-left {
    width: var(--left-w);
    flex: 0 0 var(--left-w);
    min-width: 0;
    min-height: 0;
  }

  @media (max-width: 900px) {
    .sidebar-left {
      width: 100%;
      flex: 1 1 auto;
    }
  }

  .sidebar-brand {
    display: flex;
    align-items: center;
    gap: var(--space-md);
    padding: var(--space-2xs) var(--space-xs) var(--space-xs);
  }

  .sidebar-logo {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 26px;
    height: 26px;
    flex: 0 0 auto;
    border-radius: 50%;
    background: var(--accent);
    color: var(--on-accent);
    font-size: var(--text-md);
    font-weight: 800;
  }

  .sidebar-brand strong {
    flex: 1 1 auto;
    min-width: 0;
    overflow: hidden;
    font-size: var(--text-lg);
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .sidebar-footer {
    margin: auto 0 0;
    padding: var(--space-2xs) var(--space-xs) 0;
    color: var(--text-faint);
    font-size: var(--text-xs);
  }

  .sidebar-rail {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: var(--space-2xs);
  }

  .sidebar-rail-item {
    display: flex;
    align-items: center;
    gap: var(--space-md);
    width: 100%;
    border: none;
    border-radius: var(--radius-sm);
    background: transparent;
    padding: var(--space-sm) var(--space-md);
    color: var(--text-muted);
    font-size: var(--text-md);
    font-weight: 600;
    text-align: left;
    min-height: 0;
    white-space: nowrap;
  }

  .sidebar-rail-item.active {
    background: var(--accent-soft);
    color: var(--accent-soft-text);
  }

  .sidebar-section {
    display: grid;
    gap: var(--space-sm);
    flex: 0 0 auto;
  }
</style>
