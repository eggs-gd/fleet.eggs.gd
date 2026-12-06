<script lang="ts">
  import {
    isAccordionOpen,
    updateAccordionOpen,
    workspaceAccordionKey
  } from '../../lib/dashboardState';
  import { favoriteIds } from '../../lib/favorites';
  import {
    buildSidebarTree,
    projectColor,
    projectInitial,
    projectOpenCount
  } from '../../lib/projectTree';
  import Icon from './Icon.svelte';
  import SidebarBranch from './SidebarBranch.svelte';
  import { afterUpdate } from 'svelte';
  import type { Project } from '../../lib/types';
  import { accordionOpen, rememberSidebarScroll, sidebarScrollTop } from '../../stores/layout';
  import {
    selectAllProjects,
    selectedProjectId,
    selectedWorkspaceId,
    selectProject,
    selectWorkspace
  } from '../../stores/location';
  import { projects, tasks, workspaces } from '../../stores/board';

  let treeEl: HTMLElement;

  $: tree = buildSidebarTree($workspaces, $projects, $tasks);
  $: bookmarks = $favoriteIds
    .map((id) => $projects.find((project) => project.id === id))
    .filter((project): project is Project => Boolean(project));

  function toggle(key: string, open: boolean) {
    $accordionOpen = updateAccordionOpen($accordionOpen, key, open);
  }

  function activateWorkspace(workspaceId: string, key: string, isOpen: boolean) {
    const reclick = $selectedWorkspaceId === workspaceId && !$selectedProjectId;
    selectWorkspace(workspaceId);
    if (reclick) toggle(key, !isOpen);
    else if (!isOpen) toggle(key, true);
  }

  function activateProject(projectId: string, key: string, isOpen: boolean, hasChildren: boolean) {
    const reclick = $selectedProjectId === projectId;
    selectProject(projectId);
    if (!hasChildren) return;
    if (reclick) toggle(key, !isOpen);
    else if (!isOpen) toggle(key, true);
  }

  // The tree is rebuilt on every poll; put it back where the operator left it.
  afterUpdate(() => {
    if (treeEl) treeEl.scrollTop = sidebarScrollTop();
  });
</script>

<div class="sidebar-projects">
  <p class="sidebar-section-title">Projects</p>
  <button
    type="button"
    class="sidebar-all"
    class:active={!$selectedProjectId && !$selectedWorkspaceId}
    on:click={selectAllProjects}
  >
    <span>All projects</span>
    <span class="sidebar-all-count">{$projects.length}</span>
  </button>
  {#if bookmarks.length}
    <p class="sidebar-section-title">Bookmarks</p>
    {#each bookmarks as project (project.id)}
      <button
        type="button"
        class="sidebar-project sidebar-project--root"
        class:active={$selectedProjectId === project.id}
        on:click={() => selectProject(project.id)}
      >
        <span
          class="project-mark project-mark--project"
          style="background: {projectColor(project.id)}"
        >
          {projectInitial(project.title, project.id)}
        </span>
        <span class="sidebar-project-title">{project.title || project.id}</span>
        <span class="sidebar-project-count">{projectOpenCount($tasks, project.id)}</span>
      </button>
    {/each}
  {/if}
  <div
    bind:this={treeEl}
    class="sidebar-workspaces"
    on:scroll={(event) => rememberSidebarScroll(event.currentTarget.scrollTop)}
  >
    {#each tree as node (node.workspace.id)}
      {@const wsKey = workspaceAccordionKey(node.workspace)}
      {@const wsOpen = isAccordionOpen($accordionOpen, wsKey, node.taskCount > 0)}
      {#if node.isGroup}
        <div class="sidebar-workspace">
          <button
            type="button"
            class="sidebar-space"
            class:active={$selectedWorkspaceId === node.workspace.id && !$selectedProjectId}
            aria-expanded={wsOpen}
            on:click={() => activateWorkspace(node.workspace.id, wsKey, wsOpen)}
          >
            <span
              class="project-mark project-mark--space"
              style="background: {projectColor(node.workspace.id)}"
            >
              {projectInitial(node.workspace.title, node.workspace.id)}
            </span>
            <span class="sidebar-project-title">{node.workspace.title}</span>
            <span class="sidebar-project-count">{node.taskCount}</span>
            <span class="tree-toggle" class:is-open={wsOpen} aria-hidden="true">
              <Icon name="chevron-right" size={12} />
            </span>
          </button>
          {#if wsOpen}
            <ul>
              {#if node.rootNode}
                <SidebarBranch
                  node={node.rootNode}
                  depth={1}
                  selectedProjectId={$selectedProjectId}
                  accordionOpen={$accordionOpen}
                  onActivate={activateProject}
                />
              {/if}
              {#each node.children as child (child.project.id)}
                <SidebarBranch
                  node={child}
                  depth={1}
                  selectedProjectId={$selectedProjectId}
                  accordionOpen={$accordionOpen}
                  onActivate={activateProject}
                />
              {/each}
            </ul>
          {/if}
        </div>
      {:else if node.leafProject}
        <button
          type="button"
          class="sidebar-project sidebar-project--root"
          class:active={$selectedProjectId === node.leafProject.id ||
            $selectedWorkspaceId === node.workspace.id}
          on:click={() => selectProject(node.leafProject!.id)}
        >
          <span
            class="project-mark project-mark--project"
            style="background: {projectColor(node.leafProject.id)}"
          >
            {projectInitial(node.leafProject.title, node.leafProject.id)}
          </span>
          <span class="sidebar-project-title">
            {node.leafProject.title || node.leafProject.id}
          </span>
          <span class="sidebar-project-count">{node.taskCount}</span>
        </button>
      {/if}
    {:else}
      <p class="empty">No projects yet.</p>
    {/each}
  </div>
</div>

<style>
  .sidebar-projects {
    display: flex;
    flex-direction: column;
    flex: 1 1 auto;
    gap: var(--space-sm);
    min-height: 0;
  }

  .sidebar-all {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-md);
    width: 100%;
    border: none;
    background: transparent;
    color: var(--text);
    text-align: left;
    font-weight: 700;
    font-size: var(--text-md);
    padding: var(--space-sm) var(--space-md);
    border-radius: var(--radius-sm);
    min-height: 0;
  }

  .sidebar-all:hover {
    background: var(--surface-muted);
  }

  .sidebar-all.active {
    background: var(--accent-soft);
    color: var(--accent-soft-text);
  }

  .sidebar-workspaces {
    flex: 1 1 auto;
    min-height: 0;
    min-width: 0;
    overflow-y: auto;
    overflow-x: hidden;
    display: grid;
    align-content: start;
    gap: var(--space-xs);
    padding-right: var(--space-2xs);
  }

  .sidebar-all-count {
    flex: 0 0 auto;
    color: var(--text-faint);
    font-size: var(--text-sm);
  }
</style>
