const $ = (selector) => document.querySelector(selector);
let selectedDeployment = null;

function notice(message, kind = 'success') {
  const element = $('#notice');
  element.textContent = message;
  element.className = `notice ${kind}`;
}

async function request(path, options = {}) {
  const response = await fetch(path, { headers: { 'Content-Type': 'application/json', ...(options.headers || {}) }, ...options });
  const data = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(data.error?.message || `Request failed (${response.status})`);
  return data;
}

async function loadHealth() {
  try { await request('/healthz'); $('#health-text').textContent = 'API healthy'; }
  catch { $('#health-text').textContent = 'API unavailable'; $('.dot').style.background = '#ff7895'; }
}

async function loadRepositories() {
  try {
    const data = await request('/api/v1/repositories');
    const select = $('#repository');
    select.innerHTML = data.repositories.map(repo => `<option value="${repo.id}" data-full-name="${repo.full_name}" data-branch="${repo.default_branch || 'main'}">${repo.full_name}${repo.private ? ' (private)' : ''}</option>`).join('');
    $('#project-form').classList.remove('hidden');
    $('#login-required').classList.add('hidden');
    select.addEventListener('change', () => { $('#project-name').value = select.options[select.selectedIndex].dataset.fullName.split('/').pop().toLowerCase(); $('#branch').value = select.options[select.selectedIndex].dataset.branch; });
    select.dispatchEvent(new Event('change'));
  } catch (error) { $('#project-form').classList.add('hidden'); $('#login-required').textContent = error.message.includes('login') ? 'Sign in with GitHub to load your repositories.' : error.message; }
}

async function loadProjects() {
  try {
    const data = await request('/api/v1/projects');
    const container = $('#projects');
    if (!data.projects.length) { container.innerHTML = '<div class="empty-state">No projects yet.</div>'; return; }
    container.innerHTML = data.projects.map(project => `<div class="project"><div class="project-title"><strong>${project.name}</strong><span class="badge">${project.branch}</span></div><small>${project.repository_full_name} · <a class="muted" href="http://${project.domain}" target="_blank">${project.domain}</a></small><div style="display:flex;gap:.5rem;margin-top:.7rem"><input id="sha-${project.id}" placeholder="40-character commit SHA"><button class="button ghost" data-deploy="${project.id}">Deploy</button></div></div>`).join('');
    document.querySelectorAll('[data-deploy]').forEach(button => button.addEventListener('click', () => deploy(button.dataset.deploy)));
  } catch (error) { $('#projects').innerHTML = `<div class="empty-state">${error.message}</div>`; }
}

async function deploy(projectID) {
  const sha = $(`#sha-${projectID}`).value.trim();
  if (!/^[0-9a-f]{40}$/.test(sha)) { notice('Enter a valid 40-character lowercase commit SHA.', 'error'); return; }
  try { const deployment = await request(`/api/v1/projects/${projectID}/deployments`, { method: 'POST', body: JSON.stringify({ commit_sha: sha, source_event_id: `dashboard-${Date.now()}` }) }); selectedDeployment = deployment.id; notice('Deployment queued.'); pollDeployment(); }
  catch (error) { notice(error.message, 'error'); }
}

async function pollDeployment() {
  if (!selectedDeployment) return;
  try {
    const deployment = await request(`/api/v1/deployments/${selectedDeployment}`);
    $('#deployment-status').textContent = deployment.status;
    $('#deployment-meta').textContent = `${deployment.commit_sha} · ${deployment.created_at}${deployment.failure_message ? ` · ${deployment.failure_message}` : ''}`;
    const data = await request(`/api/v1/deployments/${selectedDeployment}/logs`);
    $('#logs').textContent = data.logs.map(log => `[${log.stream}] ${log.message}`).join('\n') || 'No logs yet.';
    if (!['promoted', 'failed', 'cancelled', 'superseded'].includes(deployment.status)) setTimeout(pollDeployment, 2000);
  } catch (error) { notice(error.message, 'error'); }
}

async function bootstrap() {
  await loadHealth();
  await loadProjects();
  await loadRepositories();
}

$('#refresh-projects').addEventListener('click', loadProjects);
$('#project-form').addEventListener('submit', async (event) => {
  event.preventDefault();
  const select = $('#repository');
  const option = select.options[select.selectedIndex];
  try { await request('/api/v1/projects', { method: 'POST', body: JSON.stringify({ name: $('#project-name').value, repository_id: Number(select.value), repository_full_name: option.dataset.fullName, branch: $('#branch').value, health_path: $('#health-path').value }) }); notice('Project created and webhook registration requested.'); await loadProjects(); }
  catch (error) { notice(error.message, 'error'); }
});

bootstrap();
