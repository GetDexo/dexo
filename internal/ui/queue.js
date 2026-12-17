const DexoQueue = (() => {
  function filter(jobs, category, query) {
    const term = query.trim().toLocaleLowerCase();
    return jobs.filter((job) => {
      if (category === "uncategorized" ? Boolean(job.category) : category && job.category !== category.slice(9)) return false;
      if (!term) return true;
      return [job.id, job.output, job.url, job.category, job.state, job.type]
        .some((value) => String(value || "").toLocaleLowerCase().includes(term));
    });
  }
  return { filter };
})();

if (typeof module !== "undefined") module.exports = DexoQueue;
