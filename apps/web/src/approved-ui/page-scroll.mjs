// The shared workspace shell owns scrolling. Management uses an inner pane
// on wide screens and the page itself on phones; callers must use the same
// owner when saving, restoring or explicitly resetting a reading position.
export function workspaceScrollOwner(root) {
  if (!root) return null;
  const style = root.ownerDocument.defaultView.getComputedStyle(root);
  if (root.classList.contains('replica-page--managed') && style.overflowY === 'hidden') {
    // An async route may not have mounted its pane yet. A missing owner must
    // keep restoration pending instead of consuming the saved position.
    return root.querySelector('.replica-management-main, .replica-data-main');
  }
  return root;
}

export function resetWorkspaceScroll(root) {
  workspaceScrollOwner(root)?.scrollTo({top:0, left:0, behavior:'instant'});
}
