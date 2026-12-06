<script lang="ts">
  import {
    dependsOnList,
    launchEvaluation,
    launchOutcome,
    workspaceTitle,
    executionLabel
  } from '../../lib/taskDisplay';
  import type { TaskDraft } from '../../lib/taskDraft';
  import type { Project, Task, Workspace } from '../../lib/types';

  export let task: Task;
  export let draft: TaskDraft;
  export let workspaces: Workspace[] = [];
  export let projects: Project[] = [];
  export let statuses: string[] = [];
  export let assignees: string[] = [];

  $: sortedProjects = [...projects].sort((a, b) =>
    (a.title || a.id).localeCompare(b.title || b.id)
  );
  $: selectedProject = sortedProjects.find((project) => project.id === draft.project) || null;
  $: selectedWorkspaceId =
    selectedProject?.workspace_id || selectedProject?.id || task?.workspace_id || '';
  $: currentDependsOn = dependsOnList(task);
  $: currentProject = task.project_id || task.project || '';
  $: projectChanged = draft.project !== currentProject;
  $: milestoneOptions = projects.find((project) => project.id === currentProject)?.milestones ?? [];
</script>

<section class="detail-grid">
  <label>
    <span>Status</span>
    <select bind:value={draft.status}>
      {#each statuses as status (status)}
        <option value={status}>{status}</option>
      {/each}
    </select>
  </label>
  <label>
    <span>Priority</span>
    <select bind:value={draft.priority}>
      {#each [1, 2, 3, 4, 5] as priority (priority)}
        <option value={priority}>P{priority}</option>
      {/each}
    </select>
  </label>
  <label>
    <span>Project</span>
    <select bind:value={draft.project}>
      {#each sortedProjects as project (project.id)}
        <option value={project.id}>{project.title || project.id}</option>
      {/each}
      {#if draft.project && !sortedProjects.some((project) => project.id === draft.project)}
        <option value={draft.project}>{draft.project}</option>
      {/if}
    </select>
  </label>
  <label>
    <span>Milestone</span>
    <select bind:value={draft.milestone} disabled={projectChanged}>
      <option value="">None</option>
      {#each milestoneOptions as milestone (milestone.id)}
        <option value={milestone.id}>{milestone.title || milestone.id}</option>
      {/each}
      {#if draft.milestone && !milestoneOptions.some((milestone) => milestone.id === draft.milestone)}
        <option value={draft.milestone}>{draft.milestone}</option>
      {/if}
    </select>
    {#if projectChanged}
      <small>Moving to another project clears the milestone.</small>
    {/if}
  </label>
  <div>
    <span>Workspace</span>
    <strong>{workspaceTitle(workspaces, selectedWorkspaceId)}</strong>
  </div>
  <div>
    <span>Launch</span>
    <strong>{launchOutcome(task) || 'not evaluated'}</strong>
  </div>
  <div>
    <span>Execution</span>
    <strong>{executionLabel(task)}</strong>
  </div>
  <div>
    <span>Agent</span>
    <strong>{launchEvaluation(task).agent || task.assignee || 'unassigned'}</strong>
  </div>
  <label>
    <span>Assignee</span>
    <select bind:value={draft.assignee}>
      {#each assignees.filter((assignee) => assignee !== 'all') as assignee (assignee)}
        <option value={assignee}>{assignee}</option>
      {/each}
      {#if !assignees.includes(draft.assignee)}
        <option value={draft.assignee}>{draft.assignee || 'unassigned'}</option>
      {/if}
    </select>
  </label>
</section>

<label class="body-editor depends-editor">
  <span>Depends on (hard launch blockers)</span>
  <input bind:value={draft.dependsOn} placeholder="FLET-144, FLET-145" spellcheck="false" />
  <p class="depends-hint">
    Comma-separated prerequisite refs. Daemon will not claim/launch this task until each dependency
    is <code>done</code>. Leave empty for no gate. Waiting stays in launch evaluation — it does not
    flip status to <code>blocked</code>.
  </p>
  {#if currentDependsOn.length}
    <div class="depends-chips" aria-label="Current depends_on">
      {#each currentDependsOn as ref (ref)}
        <code>{ref}</code>
      {/each}
    </div>
  {/if}
</label>

<style>
  .depends-chips {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-sm);
    margin-top: var(--space-md);
    align-items: center;
  }

  .depends-chips code {
    font-size: var(--text-sm);
    padding: var(--space-2xs) var(--space-sm);
    border: 1px solid var(--border);
    border-radius: 4px;
    background: var(--surface-muted);
  }
</style>
