<script lang="ts">
  import Icon from './Icon.svelte';

  interface Item {
    id: string;
    label: string;
    icon?: string;
    count?: number;
  }

  export let items: Item[];
  export let activeId = '';
  export let onSelect: (id: string) => void;
</script>

<ul class="sidebar-views">
  {#each items as item (item.id)}
    <li>
      <button
        type="button"
        class="sidebar-view"
        class:active={activeId === item.id}
        on:click={() => onSelect(item.id)}
      >
        {#if item.icon}<Icon name={item.icon} size={15} />{/if}
        <span class="sidebar-view-title">{item.label}</span>
        {#if item.count !== undefined}<span class="sidebar-view-count">{item.count}</span>{/if}
      </button>
    </li>
  {/each}
</ul>

<style>
  .sidebar-views {
    display: grid;
    gap: 1px;
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .sidebar-view {
    display: flex;
    align-items: center;
    gap: var(--space-md);
    width: 100%;
    border: none;
    background: transparent;
    text-align: left;
    font-size: var(--text-md);
    color: var(--text-muted);
    padding: var(--space-sm) var(--space-md);
    border-radius: var(--radius-sm);
    min-height: 0;
  }

  .sidebar-view:hover {
    background: var(--surface-muted);
    color: var(--text);
  }

  .sidebar-view.active {
    background: var(--accent-soft);
    color: var(--accent-soft-text);
    font-weight: 600;
  }

  .sidebar-view-title {
    flex: 1 1 auto;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .sidebar-view-count {
    flex: 0 0 auto;
    color: var(--text-faint);
    font-size: var(--text-sm);
  }
</style>
