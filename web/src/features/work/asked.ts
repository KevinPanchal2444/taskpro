import type { Asked } from '../../api/live/lists'

/** Everything that is assigned to whoever asks and not done, from every project that is not archived. */
export const askMyWork: Asked = {
  filter: [
    { field: 'assignee', op: 'in', values: ['me'] },
    { field: 'status_category', op: 'not_in', values: ['done', 'cancelled'] },
  ],
  sort: [
    { field: 'due_date', direction: 'asc' },
    { field: 'priority', direction: 'desc' },
  ],
}
