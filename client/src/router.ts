import { createRouter, createWebHistory } from 'vue-router'
import Library from './views/Library.vue'
import Review from './views/Review.vue'
import Workbench from './views/Workbench.vue'

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', name: 'library', component: Library },
    { path: '/w/:workId', name: 'workbench', component: Workbench, props: true },
    { path: '/w/:workId/review', name: 'review', component: Review, props: true },
  ],
})
