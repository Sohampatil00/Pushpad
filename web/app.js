const $ = (selector) => document.querySelector(selector);
let selectedDeployment = null;
let localMode = false;
let sharedProjects = new Set();
let eventSource = null;
let pollTimer = null;
const escapeHtml = (value) => String(value).replace(/[&<>'"]/g, character => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', "'": '&#39;', '"': '&quot;' }[character]));

function notice(message, kind = 'success') {
  const element = $('#notice');
  element.textContent = message;
  element.className = `notice ${kind}`;
}

async function request(path, options = {}) {
  const csrf = document.cookie.split('; ').find(value => value.startsWith('pushpad_csrf='))?.split('=')[1];
  const method = (options.method || 'GET').toUpperCase();
  const csrfHeader = csrf && !['GET', 'HEAD', 'OPTIONS'].includes(method) ? { 'X-CSRF-Token': decodeURIComponent(csrf) } : {};
  const response = await fetch(path, { ...options, headers: { 'Content-Type': 'application/json', ...csrfHeader, ...(options.headers || {}) } });
  const data = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(data.error?.message || `Request failed (${response.status})`);
  return data;
}

async function loadHealth() {
  try { await request('/healthz'); $('#health-text').textContent = 'API healthy'; }
  catch { $('#health-text').textContent = 'API unavailable'; $('.dot').style.background = '#ff7895'; }
}

async function loadRepositories() {
  if (localMode) {
    $('#repository').parentElement.classList.add('hidden');
    $('#repository').required = false;
    $('#manual-repo').classList.remove('hidden');
    $('#repository-name').required = true;
    $('#repository-id').required = true;
    $('#project-form').classList.remove('hidden');
    $('#login-required').classList.add('hidden');
    return;
  }
  try {
    const data = await request('/api/v1/repositories');
    const select = $('#repository');
    select.replaceChildren(...data.repositories.map(repo => {
      const option = new Option(repo.full_name + (repo.private ? ' (private)' : ''), repo.id);
      option.dataset.fullName = repo.full_name;
      option.dataset.branch = repo.default_branch || 'main';
      return option;
    }));
    if (!select.options.length) { $('#login-required').textContent = 'No accessible repositories found.'; return; }
    $('#project-form').classList.remove('hidden');
    $('#login-required').classList.add('hidden');
    select.addEventListener('change', () => { $('#project-name').value = select.options[select.selectedIndex].dataset.fullName.split('/').pop().toLowerCase(); $('#branch').value = select.options[select.selectedIndex].dataset.branch; });
    select.dispatchEvent(new Event('change'));
  } catch (error) { $('#project-form').classList.add('hidden'); $('#login-required').textContent = error.message.includes('login') ? 'Sign in with GitHub to load your repositories.' : error.message; }
}

async function loadProjects() {
  try {
    const data = await request('/api/v1/projects');
    sharedProjects = new Set(data.projects.filter(p => p.read_only).map(p => p.id));
    const container = $('#projects');
    if (!data.projects.length) { container.innerHTML = '<div class="empty-state">No projects yet.</div>'; return; }
    container.innerHTML = data.projects.map(project => `<div class="project"><div class="project-title"><strong>${escapeHtml(project.name)}</strong><span class="badge">${escapeHtml(project.branch)}</span></div><small>${escapeHtml(project.repository_full_name)} · <a class="muted" href="${location.protocol}//${encodeURIComponent(project.domain)}" target="_blank">${escapeHtml(project.domain)}</a></small><div style="display:flex;gap:.5rem;margin-top:.7rem"><input id="sha-${project.id}" placeholder="40-character commit SHA"><button class="button ghost" data-deploy="${project.id}">Deploy</button></div><div id="history-${project.id}" class="history muted">Loading deployment history…</div></div>`).join('');
    document.querySelectorAll('[data-deploy]').forEach(button => button.addEventListener('click', () => deploy(button.dataset.deploy)));
    data.projects.forEach(project => {
      const target = $('#history-'+project.id);
      if (project.deleting) { target.parentElement.textContent = project.name+' · Removal pending'; return; }
      if (project.read_only) {
        target.parentElement.querySelector('[data-deploy]').parentElement.textContent = 'Shared with you · Read only';
        return;
      }
      if (project.branch.startsWith('preview:')) {
        const label = document.createElement('p');
        label.textContent = 'Preview for PR #' + project.branch.split(':').pop() + ' · Managed by GitHub';
        target.parentElement.querySelector('.badge').textContent = 'Preview';
        const remove = document.createElement('button');
        remove.className = 'button ghost';
        remove.textContent = 'Remove preview';
        remove.onclick = async () => {
          if (!confirm('Remove this preview and its history?')) return;
          try { await request('/api/v1/projects/'+project.id,{method:'DELETE'}); await loadProjects(); }
          catch(error) { notice(error.message,'error'); }
        };
        target.before(label, remove);
        return;
      }
      const settings = document.createElement('details');
      settings.innerHTML = '<summary>Project settings</summary><form><label>Display name<input name="name" required></label><label>Branch<input name="branch" required></label><label>Health path<input name="health_path" required></label><label>Replace runtime environment (JSON object, blank keeps existing values, {} clears)<textarea name="environment" autocomplete="off" spellcheck="false"></textarea></label><button class="button primary">Save settings</button><button type="button" class="button ghost">Delete project</button></form>';
      const form = settings.querySelector('form');
      for (const key of ['name','branch','health_path']) form.elements[key].value = project[key];
      form.onsubmit = async event => {
        event.preventDefault();
        try {
          const body = Object.fromEntries(new FormData(form));
          if (body.environment.trim()) body.environment = JSON.parse(body.environment); else delete body.environment;
          await request('/api/v1/projects/'+project.id,{method:'PATCH',body:JSON.stringify(body)});
          notice('Saved. Redeploy to apply runtime changes.'); await loadProjects();
        } catch(error){notice(error.message,'error');}
      };
      form.querySelector('[type=button]').onclick = async () => {
        if (!confirm('Delete '+project.name+' and its deployments, logs and secrets?')) return;
        try { await request('/api/v1/projects/'+project.id,{method:'DELETE'}); notice('Removal queued. Refresh after the worker runs.'); await loadProjects(); }
        catch(error){notice(error.message,'error');}
      };
      target.before(settings);
    });
    data.projects = data.projects.filter(p => !p.deleting);
    await Promise.all(data.projects.map(project => loadDeploymentHistory(project.id)));
    document.querySelectorAll('[data-rollback]').forEach(button => button.addEventListener('click', () => rollback(button.dataset.rollback)));
    if (!localMode) {
      data.projects.forEach(project => {
        if (project.read_only || project.branch.startsWith('preview:')) return;
        const button = document.createElement('button');
        button.className = 'button ghost';
        button.textContent = 'Register webhook';
        button.addEventListener('click', async () => {
          try { await request(`/api/v1/projects/${project.id}/webhook`,{method:'POST'}); notice('Webhook registered.'); }
          catch (error) { notice(error.message,'error'); }
        });
        $(`#history-${project.id}`).before(button);
      });
    }
  } catch (error) { $('#projects').textContent = error.message; }
}

async function loadDeploymentHistory(projectID) {
  const element = $(`#history-${projectID}`);
  try {
    const data = await request(`/api/v1/projects/${projectID}/deployments`);
    if (!data.deployments.length) { element.textContent = 'No deployments yet.'; return; }
    element.innerHTML = data.deployments.map(deployment => {
      const canRollback = !sharedProjects.has(projectID) && ['promoted', 'superseded', 'rolled_back'].includes(deployment.status);
      return `<div class="history-row"><span><strong>${escapeHtml(deployment.status)}</strong> · ${escapeHtml(deployment.commit_sha.slice(0, 8))}</span><button class="button ghost" data-inspect="${deployment.id}">Logs</button>${canRollback ? `<button class="button ghost" data-rollback="${deployment.id}">Rollback</button>` : ''}</div>`;
    }).join('');
    element.querySelectorAll('[data-inspect]').forEach(button => button.addEventListener('click', () => inspectDeployment(button.dataset.inspect)));
  } catch (error) { element.textContent = error.message; }
}

async function rollback(deploymentID) {
  try { const deployment = await request(`/api/v1/deployments/${deploymentID}/rollback`, { method: 'POST' }); notice('Rollback queued.'); await loadProjects(); inspectDeployment(deployment.id); }
  catch (error) { notice(error.message, 'error'); }
}

async function deploy(projectID) {
  const sha = $(`#sha-${projectID}`).value.trim();
  if (!/^[0-9a-f]{40}$/.test(sha)) { notice('Enter a valid 40-character lowercase commit SHA.', 'error'); return; }
  try { const deployment = await request(`/api/v1/projects/${projectID}/deployments`, { method: 'POST', body: JSON.stringify({ commit_sha: sha, source_event_id: `dashboard-${crypto.randomUUID?.() || Date.now()}` }) }); notice('Deployment queued.'); await loadProjects(); inspectDeployment(deployment.id); }
  catch (error) { notice(error.message, 'error'); }
}

function inspectDeployment(id) {
  eventSource?.close();
  clearTimeout(pollTimer);
  selectedDeployment = id;
  $('#logs').textContent = ''; $('#runtime-logs').textContent = 'Waiting for application logs…';
  $('#deployment-metrics').textContent = '';
  eventSource = new EventSource(`/api/v1/deployments/${id}/logs/stream`);
  eventSource.addEventListener('log', event => {
    if (selectedDeployment !== id) return;
    const log = JSON.parse(event.data);
    $('#logs').textContent += `[${log.stream}] ${log.message}\n`;
    $('#logs').scrollTop = $('#logs').scrollHeight;
  });
  eventSource.addEventListener('deployment', () => {
    if (selectedDeployment !== id) return;
    eventSource.close();
    loadProjects();
  });
  pollDeployment(id);
}

async function pollDeployment(id) {
  if (selectedDeployment !== id) return;
  try {
    const deployment = await request(`/api/v1/deployments/${id}`);
    if (selectedDeployment !== id) return;
    $('#deployment-status').textContent = deployment.status;
    $('#deployment-meta').textContent = `${deployment.commit_sha} · ${deployment.created_at}${deployment.failure_message ? ` · ${deployment.failure_message}` : ''}`;
    $('#cancel-deployment').classList.toggle('hidden', sharedProjects.has(deployment.project_id) || !['queued','building','starting','health_checking'].includes(deployment.status));
    const terminal = ['promoted', 'failed', 'cancelled', 'superseded', 'rolled_back'].includes(deployment.status);
    if (terminal) {
      const data = await request(`/api/v1/deployments/${id}/logs`);
      const metrics = await request(`/api/v1/projects/${deployment.project_id}/metrics?limit=100`);
      if (selectedDeployment !== id) return;
      eventSource?.close();
      $('#logs').textContent = (data.logs || []).map(log => `[${log.stream}] ${log.message}`).join('\n') || 'No logs yet.';
      const snapshot = await request(`/api/v1/deployments/${id}/runtime-logs`);
      if (selectedDeployment !== id) return;
      $('#runtime-logs').textContent = snapshot.logs || 'No application logs collected yet.';
      const sample = (metrics.metrics || []).find(m => m.deployment_id === id);
      $('#deployment-metrics').textContent = sample ? `CPU ${sample.cpu_percent.toFixed(1)}% · Memory ${(sample.memory_bytes / 1048576).toFixed(1)} MiB · Uptime ${sample.uptime_seconds}s · ${sample.healthy ? 'Healthy' : 'Unhealthy'}` : 'No resource samples yet.';
      if (deployment.status === 'promoted') pollTimer = setTimeout(() => pollDeployment(id), 15000);
    } else {
      pollTimer = setTimeout(() => pollDeployment(id), 2000);
    }
  } catch (error) { notice(error.message, 'error'); }
}

async function bootstrap() {
  await loadHealth();
  try {
    const me = await request('/me');
    localMode = !!me.local_mode;
    if (localMode) $('#auth-controls').textContent = 'Local development mode';
    if (me.authenticated) {
      const logout = document.createElement('button');
      logout.className = 'button ghost';
      logout.textContent = 'Sign out';
      logout.addEventListener('click', async () => { await request('/auth/logout',{method:'POST'}); location.reload(); });
      $('#auth-controls').replaceChildren(logout);
    }
  } catch (error) { notice(error.message, 'error'); }
  await loadProjects();
  await loadRepositories();
}

$('#refresh-projects').addEventListener('click', loadProjects);
$('#cancel-deployment').addEventListener('click', async () => {
  if (!selectedDeployment) return;
  try { await request(`/api/v1/deployments/${selectedDeployment}/cancel`, {method:'POST'}); notice('Deployment cancelled.'); await loadProjects(); }
  catch (error) { notice(error.message,'error'); }
});
$('#project-form').addEventListener('submit', async (event) => {
  event.preventDefault();
  const select = $('#repository');
  const option = select.options[select.selectedIndex];
  try { await request('/api/v1/projects', { method: 'POST', body: JSON.stringify({ name: $('#project-name').value, repository_id: Number(localMode ? $('#repository-id').value : select.value), repository_full_name: localMode ? $('#repository-name').value.trim() : option.dataset.fullName, branch: $('#branch').value, health_path: $('#health-path').value }) }); notice(localMode ? 'Project created. Deploy using a commit SHA.' : 'Project created and webhook registered.'); await loadProjects(); }
  catch (error) { notice(error.message, 'error'); await loadProjects(); }
});

bootstrap();
