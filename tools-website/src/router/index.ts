import { createRouter, createWebHistory } from 'vue-router'

const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes: [
    {
      path: '/',
      name: 'blank',
      component: () => import('../views/CleanView.vue')
    },
    {
      path: '/myip',
      name: 'myip',
      component: () => import('../views/BodyMyIPView.vue')
    },
    {
      path: '/domain-lookup',
      name: 'domain-lookup',
      component: () => import('../views/BodyDomainView.vue')
    },
    {
      path: '/ip-lookup',
      name: 'ip-lookup',
      component: () => import('../views/BodyIPView.vue')
    },
    {
      path: '/mail',
      name: 'mail',
      component: () => import('../views/BodyMailView.vue')
    },
    {
      path: '/pasw-gen',
      name: 'pasw-gen',
      component: () => import('../views/BodyPasswordView.vue')
    },
    {
      path: '/impress',
      name: 'impress',
      component: () => import('../views/BodyImpressView.vue')
    },
    {
      path: '/privacy',
      name: 'privacy',
      component: () => import('../views/BodyPrivacyView.vue')
    },
    {
      path: '/qrcode',
      name: 'qrcode',
      component: () => import('../views/BodyQRcode.vue')
    },
    {
      path: '/svgtofav',
      name: 'svgtofav',
      component: () => import('../views/BodySVGtoFavicon.vue')
    },
    {
      path: '/pdf',
      name: 'pdf',
      component: () => import('../views/BodyPDFWorkbench.vue')
    },
  ],
})

export default router
