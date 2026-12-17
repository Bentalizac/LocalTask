import { useEffect, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { listProjects } from '../api'
import { AddProjectModal } from '../components/AddProjectModal'
import type { ProjectSummary } from '../types'
import { AttentionControls } from '../attention/AttentionControls'
import { useAttention } from '../attention/AttentionContext'
import { AssigneeChip, NeedsHumanBadge } from '../components/Badges'
import { relativeTime } from '../time'
import { Markdown } from '../components/Markdown'

export function ProjectListPage() {
  const [projects, setProjects] = useState<ProjectSummary[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [showAdd, setShowAdd] = useState(false)
  const navigate = useNavigate()
  const { items } = useAttention()
  const waiting = items ?? []

  function reload() {
    listProjects()
      .then(setProjects)
      .catch((err) => setError(err instanceof Error ? err.message : 'Failed to load projects'))
  }

  useEffect(reload, [])

  function handleAdded(projectName: string) {
    setShowAdd(false)
    navigate(`/projects/${encodeURIComponent(projectName)}`)
  }

  return (
    <div className="app-shell">
      <header className="topbar">
        <span className="topbar-brand">LocalTask</span>
        <span className="topbar-spacer" />
        <AttentionControls />
      </header>
      <div className="page">
        <div className="page-header">
          <h1>Projects</h1>
          <button className="btn btn-primary" onClick={() => setShowAdd(true)}>
            + Add Project
          </button>
        </div>
        {error && <div className="error-banner">{error}</div>}
        {waiting.length > 0 && (
          <div className="card card-pad needs-you-panel">
            <h2 className="section-title">Needs you ({waiting.length})</h2>
            {waiting.map(({ project, ticket: t }) => (
              <Link
                key={`${project}/${t.id}`}
                to={`/projects/${encodeURIComponent(project)}/tickets/${encodeURIComponent(t.id)}`}
                className="needs-you-row"
              >
                <div className="needs-you-head">
                  <NeedsHumanBadge request={t.needs_human} />
                  <span className="needs-you-project">{project}</span>
                  <span className="mini-ticket-id">{t.id}</span>
                  <span className="mini-ticket-title">{t.title}</span>
                  {t.needs_human?.requested_by && <AssigneeChip name={t.needs_human.requested_by} />}
                  {t.needs_human?.requested_at && (
                    <span className="activity-time" title={t.needs_human.requested_at}>
                      {relativeTime(t.needs_human.requested_at)}
                    </span>
                  )}
                </div>
                <div className="needs-you-request">
                  <Markdown inline text={t.needs_human?.request ?? ''} />
                </div>
              </Link>
            ))}
          </div>
        )}
        {!projects && !error && <div className="loading">Loading…</div>}
        {projects && projects.length === 0 && (
          <div className="empty-note">
            No projects configured yet. Click "+ Add Project" to browse to one.
          </div>
        )}
        <div className="project-list">
          {projects?.map((p) => (
            <Link
              key={p.name}
              to={`/projects/${encodeURIComponent(p.name)}`}
              className="card project-list-item"
            >
              <div className="project-list-item-name">{p.name}</div>
              {p.description && <div className="project-list-item-desc">{p.description}</div>}
              <div className="project-list-item-desc">
                {p.metrics.total} tickets
                {waiting.some((w) => w.project === p.name) && (
                  <span className="attention-pill attention-pill-sm">
                    ● {waiting.filter((w) => w.project === p.name).length} need you
                  </span>
                )}
              </div>
            </Link>
          ))}
        </div>
      </div>
      {showAdd && <AddProjectModal onClose={() => setShowAdd(false)} onAdded={handleAdded} />}
    </div>
  )
}
